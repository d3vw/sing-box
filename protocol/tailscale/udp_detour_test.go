//go:build with_tailscale && !ts_omit_udptransport

package tailscale

import (
	"context"
	"net"
	"net/netip"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/adapter/outbound"
	"github.com/sagernet/sing-box/common/dialer"
	"github.com/sagernet/sing-box/common/mux"
	"github.com/sagernet/sing-box/common/uot"
	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing-box/protocol/group"
	"github.com/sagernet/sing-box/protocol/shadowsocks"
	"github.com/sagernet/sing-box/protocol/trojan"
	"github.com/sagernet/sing-box/protocol/vless"
	"github.com/sagernet/sing-box/route"
	trojanprotocol "github.com/sagernet/sing-box/transport/trojan"
	"github.com/sagernet/sing-shadowsocks/shadowaead"
	vlessprotocol "github.com/sagernet/sing-vmess/vless"
	"github.com/sagernet/sing/common/buf"
	"github.com/sagernet/sing/common/bufio"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
	"github.com/sagernet/sing/service"
	"github.com/sagernet/tailscale/net/netmon"
	"github.com/sagernet/tailscale/net/netns"
	"github.com/sagernet/tailscale/net/stun"
	"github.com/sagernet/tailscale/tsnet"
	"github.com/sagernet/tailscale/types/nettype"
	"github.com/sagernet/tailscale/util/eventbus"
	"github.com/sagernet/tailscale/util/usermetric"
	"github.com/sagernet/tailscale/wgengine/magicsock"

	"github.com/stretchr/testify/require"
)

func TestUDPDetourShadowsocks(t *testing.T) {
	for _, mode := range []struct {
		name      string
		multiplex *option.OutboundMultiplexOptions
		uot       *option.UDPOverTCPOptions
	}{
		{name: "native"},
		{name: "multiplex", multiplex: &option.OutboundMultiplexOptions{Enabled: true}},
		{name: "uot-v2", uot: &option.UDPOverTCPOptions{Enabled: true, Version: 2}},
		{name: "uot-v1", uot: &option.UDPOverTCPOptions{Enabled: true, Version: 1}},
	} {
		t.Run(mode.name, func(t *testing.T) {
			testUDPDetourShadowsocks(t, mode.multiplex, mode.uot)
		})
	}
}

func testUDPDetourShadowsocks(t *testing.T, multiplex *option.OutboundMultiplexOptions, udpOverTCP *option.UDPOverTCPOptions) {
	ctx := t.Context()
	logger := log.NewNOPFactory().Logger()
	server := listenLoopbackUDP(t)
	firstTarget := listenLoopbackUDP(t)
	secondTarget := listenLoopbackUDP(t)
	const method = "aes-128-gcm"
	const password = "udp-detour-test"

	serverDialer, err := dialer.NewDefault(ctx, option.DialerOptions{})
	require.NoError(t, err)
	connections := route.NewConnectionManager(ctx, logger)
	proxyRouter, err := mux.NewRouterWithOptions(
		uot.NewRouter(&udpDetourTestRouter{connections: connections, dialer: serverDialer}, logger),
		logger, option.InboundMultiplexOptions{Enabled: multiplex != nil},
	)
	require.NoError(t, err)
	//nolint:staticcheck // The Shadowsocks service expects a legacy upstream handler.
	proxyService, err := shadowaead.NewService(method, nil, password, 5, adapter.NewLegacyUpstreamHandler(
		adapter.InboundContext{}, proxyRouter.RouteConnection, proxyRouter.RoutePacketConnection, nil,
	))
	require.NoError(t, err)
	serveDone := make(chan struct{})
	go func() {
		defer close(serveDone)
		for {
			packet := buf.NewPacket()
			n, source, err := server.ReadFromUDPAddrPort(packet.FreeBytes())
			if err != nil {
				packet.Release()
				return
			}
			packet.Truncate(n)
			err = proxyService.NewPacket(ctx, bufio.NewPacketConn(server), packet, M.Metadata{Source: M.SocksaddrFromNetIP(source)})
			if err != nil {
				t.Error(err)
			}
		}
	}()
	t.Cleanup(func() {
		server.Close()
		<-serveDone
	})

	serverAddr := server.LocalAddr().(*net.UDPAddr).AddrPort()
	if multiplex != nil || udpOverTCP != nil {
		tcpServer, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IP{127, 0, 0, 1}})
		require.NoError(t, err)
		serverAddr = tcpServer.Addr().(*net.TCPAddr).AddrPort()
		serveDone := make(chan struct{})
		go func() {
			defer close(serveDone)
			for {
				conn, err := tcpServer.AcceptTCP()
				if err != nil {
					return
				}
				go func() {
					defer conn.Close()
					proxyService.NewConnection(ctx, conn, M.Metadata{Source: M.SocksaddrFromNet(conn.RemoteAddr())})
				}()
			}
		}()
		t.Cleanup(func() {
			tcpServer.Close()
			<-serveDone
		})
	}

	registry := outbound.NewRegistry()
	shadowsocks.RegisterOutbound(registry)
	group.RegisterSelector(registry)
	manager := outbound.NewManager(registry, nil, "")
	outboundCtx := service.ContextWith[adapter.OutboundManager](ctx, manager)
	require.NoError(t, manager.Create(outboundCtx, nil, logger, "proxy", "shadowsocks", &option.ShadowsocksOutboundOptions{
		ServerOptions: option.ServerOptions{Server: serverAddr.Addr().String(), ServerPort: serverAddr.Port()},
		Method:        method,
		Password:      password,
		Multiplex:     multiplex,
		UDPOverTCP:    udpOverTCP,
	}))
	proxy, _ := manager.Outbound("proxy")
	scope := adapter.NewScope(ctx, logger)
	t.Cleanup(func() { scope.Close() })
	require.NoError(t, proxy.(*shadowsocks.Outbound).Start(adapter.StartStateInitialize, scope))
	detour := "proxy"
	if multiplex != nil {
		require.NoError(t, manager.Create(outboundCtx, nil, logger, "group", "selector", &option.SelectorOutboundOptions{Outbounds: []string{"proxy"}}))
		selected, _ := manager.Outbound("group")
		require.NoError(t, selected.(*group.Selector).Start(adapter.StartStateStart, scope))
		detour = "group"
	}
	endpoint := &Endpoint{ctx: outboundCtx, logger: logger, detour: detour, server: new(tsnet.Server)}
	exerciseProxyUDP(t, endpoint, firstTarget, secondTarget, multiplex != nil)
}

func TestUDPDetourVLESS(t *testing.T) {
	ctx := t.Context()
	logger := log.NewNOPFactory().Logger()
	firstTarget := listenLoopbackUDP(t)
	secondTarget := listenLoopbackUDP(t)
	vlessService := vlessprotocol.NewService[int](logger, newUDPDetourHandler(t))
	const userID = "11111111-1111-1111-1111-111111111111"
	vlessService.UpdateUsers([]int{0}, []string{userID}, []string{""})
	serverAddr := serveUDPDetourTCP(t, vlessService.NewConnection)

	registry := outbound.NewRegistry()
	vless.RegisterOutbound(registry)
	manager := outbound.NewManager(registry, nil, "")
	outboundCtx := service.ContextWith[adapter.OutboundManager](ctx, manager)
	packetEncoding := "xudp"
	require.NoError(t, manager.Create(outboundCtx, nil, logger, "proxy", "vless", &option.VLESSOutboundOptions{
		ServerOptions:  option.ServerOptions{Server: serverAddr.Addr().String(), ServerPort: serverAddr.Port()},
		UUID:           userID,
		PacketEncoding: &packetEncoding,
		Multiplex:      &option.OutboundMultiplexOptions{Enabled: true, Protocol: "smux"},
	}))
	proxy, _ := manager.Outbound("proxy")
	scope := adapter.NewScope(ctx, logger)
	t.Cleanup(func() { scope.Close() })
	require.NoError(t, proxy.(*vless.Outbound).Start(adapter.StartStateInitialize, scope))
	endpoint := &Endpoint{ctx: outboundCtx, logger: logger, detour: "proxy", server: new(tsnet.Server)}
	exerciseProxyUDP(t, endpoint, firstTarget, secondTarget, true)

	require.NoError(t, manager.Create(outboundCtx, nil, logger, "xudp", "vless", &option.VLESSOutboundOptions{
		ServerOptions:  option.ServerOptions{Server: serverAddr.Addr().String(), ServerPort: serverAddr.Port()},
		UUID:           userID,
		PacketEncoding: &packetEncoding,
	}))
	xudpEndpoint := &Endpoint{ctx: outboundCtx, logger: logger, detour: "xudp", server: new(tsnet.Server)}
	require.NoError(t, xudpEndpoint.configureUDPDetour())
	conn, err := xudpEndpoint.server.ListenPacketFunc(ctx, "udp4", ":0")
	require.NoError(t, err)
	t.Cleanup(func() { conn.Close() })
	require.NoError(t, conn.SetWriteDeadline(time.Now().Add(5*time.Second)))
	_, err = conn.WriteToUDPAddrPort([]byte("xudp"), firstTarget.LocalAddr().(*net.UDPAddr).AddrPort())
	require.ErrorContains(t, err, "requires multiplex or packetaddr")
}

func TestUDPDetourTrojan(t *testing.T) {
	for _, mode := range []struct {
		name      string
		multiplex *option.OutboundMultiplexOptions
	}{
		{name: "plain"},
		{name: "smux", multiplex: &option.OutboundMultiplexOptions{Enabled: true, Protocol: "smux", Padding: true}},
	} {
		t.Run(mode.name, func(t *testing.T) {
			ctx := t.Context()
			logger := log.NewNOPFactory().Logger()
			secret := t.Name()
			server := trojanprotocol.NewService[int](newUDPDetourHandler(t), nil, logger)
			require.NoError(t, server.UpdateUsers([]int{0}, []string{secret}))
			serverAddr := serveUDPDetourTCP(t, server.NewConnection)

			registry := outbound.NewRegistry()
			trojan.RegisterOutbound(registry)
			manager := outbound.NewManager(registry, nil, "")
			outboundCtx := service.ContextWith[adapter.OutboundManager](ctx, manager)
			require.NoError(t, manager.Create(outboundCtx, nil, logger, "proxy", "trojan", &option.TrojanOutboundOptions{
				ServerOptions: option.ServerOptions{Server: serverAddr.Addr().String(), ServerPort: serverAddr.Port()},
				Password:      secret,
				Multiplex:     mode.multiplex,
			}))
			proxy, _ := manager.Outbound("proxy")
			scope := adapter.NewScope(ctx, logger)
			t.Cleanup(func() { scope.Close() })
			require.NoError(t, proxy.(*trojan.Outbound).Start(adapter.StartStateInitialize, scope))
			endpoint := &Endpoint{ctx: outboundCtx, logger: logger, detour: "proxy", server: new(tsnet.Server)}
			exerciseProxyUDP(t, endpoint, listenLoopbackUDP(t), listenLoopbackUDP(t), true)
		})
	}
}

func newUDPDetourHandler(t *testing.T) *udpDetourHandler {
	t.Helper()
	ctx := t.Context()
	logger := log.NewNOPFactory().Logger()
	serverDialer, err := dialer.NewDefault(ctx, option.DialerOptions{})
	require.NoError(t, err)
	connections := route.NewConnectionManager(ctx, logger)
	proxyRouter, err := mux.NewRouterWithOptions(
		&udpDetourTestRouter{connections: connections, dialer: serverDialer},
		logger, option.InboundMultiplexOptions{Enabled: true},
	)
	require.NoError(t, err)
	return &udpDetourHandler{router: proxyRouter}
}

func serveUDPDetourTCP(t *testing.T, handle func(context.Context, net.Conn, M.Socksaddr, N.CloseHandlerFunc) error) netip.AddrPort {
	t.Helper()
	ctx := t.Context()
	tcpServer, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	serveDone := make(chan struct{})
	go func() {
		defer close(serveDone)
		for {
			conn, err := tcpServer.Accept()
			if err != nil {
				return
			}
			// On success the handler owns the connection, including asynchronous UDP forwarding.
			go func() {
				if err := handle(ctx, conn, M.SocksaddrFromNet(conn.RemoteAddr()), nil); err != nil {
					conn.Close()
				}
			}()
		}
	}()
	t.Cleanup(func() {
		tcpServer.Close()
		<-serveDone
	})
	return tcpServer.Addr().(*net.TCPAddr).AddrPort()
}

type udpDetourHandler struct {
	router adapter.ConnectionRouterEx
}

func (h *udpDetourHandler) NewConnectionEx(ctx context.Context, conn net.Conn, source M.Socksaddr, destination M.Socksaddr, onClose N.CloseHandlerFunc) {
	h.router.RouteConnectionEx(ctx, conn, adapter.InboundContext{Source: source, Destination: destination}, onClose)
}

func (h *udpDetourHandler) NewPacketConnectionEx(ctx context.Context, conn N.PacketConn, source M.Socksaddr, destination M.Socksaddr, onClose N.CloseHandlerFunc) {
	h.router.RoutePacketConnectionEx(ctx, conn, adapter.InboundContext{Source: source, Destination: destination}, onClose)
}

func exerciseProxyUDP(t *testing.T, endpoint *Endpoint, firstTarget *net.UDPConn, secondTarget *net.UDPConn, checkTimeout bool) {
	t.Helper()
	ctx := t.Context()
	require.NoError(t, endpoint.configureUDPDetour())
	listen := endpoint.server.ListenPacketFunc
	_, err := listen(ctx, "udp6", ":0")
	require.ErrorIs(t, err, errProxyUDPUnsupported)
	_, err = listen(ctx, "udp4", ":41641")
	require.ErrorIs(t, err, errProxyUDPUnsupported)

	bus := eventbus.New()
	t.Cleanup(bus.Close)
	var packetConn nettype.PacketConn
	monitor, err := netmon.New(bus, t.Logf, netmon.Hooks{
		Control: endpoint.server.ControlFunc,
		ListenPacket: func(ctx context.Context, network, address string) (nettype.PacketConn, error) {
			conn, err := listen(ctx, network, address)
			if err == nil {
				packetConn = conn
			}
			return conn, err
		},
	})
	require.NoError(t, err)
	t.Cleanup(func() { monitor.Close() })
	_, err = netns.Listener(t.Logf, monitor).ListenPacket(ctx, "udp4", "127.0.0.1:0")
	require.ErrorIs(t, err, errProxyUDPUnsupported)
	magic, err := magicsock.NewConn(magicsock.Options{NetMon: monitor, EventBus: bus, Logf: t.Logf, Metrics: new(usermetric.Registry)})
	require.NoError(t, err)
	t.Cleanup(func() { magic.Close() })
	require.NotNil(t, packetConn)
	require.Zero(t, magic.LocalPort())
	_, err = netip.ParseAddrPort(packetConn.LocalAddr().String())
	require.Error(t, err, "the peer relay server must reject the virtual listener")
	require.NoError(t, packetConn.SetDeadline(time.Now().Add(5*time.Second)))

	stunAddress := firstTarget.LocalAddr().(*net.UDPAddr).AddrPort()
	transaction := stun.NewTxID()
	_, err = packetConn.WriteToUDPAddrPort(stun.Request(transaction), stunAddress)
	require.NoError(t, err)
	packet := make([]byte, 128)
	n, stunSource, err := firstTarget.ReadFromUDPAddrPort(packet)
	require.NoError(t, err)
	requestID, err := stun.ParseBindingRequest(packet[:n])
	require.NoError(t, err)
	require.Equal(t, transaction, requestID)
	_, err = firstTarget.WriteToUDPAddrPort(stun.Response(requestID, stunSource), stunSource)
	require.NoError(t, err)
	n, replySource, err := packetConn.ReadFromUDPAddrPort(packet)
	require.NoError(t, err)
	require.Equal(t, stunAddress, replySource)
	responseID, mappedAddress, err := stun.ParseResponse(packet[:n])
	require.NoError(t, err)
	require.Equal(t, transaction, responseID)

	// Exercise a full-size tunnel datagram after the small STUN exchange.
	peerSource := roundTripUDPDetour(t, packetConn, secondTarget, strings.Repeat("peer", 320))
	require.Equal(t, mappedAddress, peerSource, "STUN and the peer must see the same proxy egress socket")

	if checkTimeout {
		require.NoError(t, packetConn.SetReadDeadline(time.Now().Add(20*time.Millisecond)))
		_, _, err = packetConn.ReadFromUDPAddrPort(packet)
		require.ErrorIs(t, err, os.ErrDeadlineExceeded)
		require.NoError(t, packetConn.SetReadDeadline(time.Time{}))
		roundTripUDPDetour(t, packetConn, secondTarget, "after timeout")
	}

	oldBinding := packetConn
	magic.Rebind()
	require.NotSame(t, oldBinding, packetConn)
	_, err = oldBinding.WriteToUDPAddrPort([]byte("closed"), stunAddress)
	require.ErrorIs(t, err, net.ErrClosed)
	require.NoError(t, packetConn.SetDeadline(time.Now().Add(5*time.Second)))
	roundTripUDPDetour(t, packetConn, firstTarget, "rebound")
}

type udpDetourTestRouter struct {
	adapter.ConnectionRouterEx
	connections *route.ConnectionManager
	dialer      N.Dialer
}

func (r *udpDetourTestRouter) RoutePacketConnection(ctx context.Context, conn N.PacketConn, metadata adapter.InboundContext) error {
	done := make(chan struct{})
	r.RoutePacketConnectionEx(ctx, conn, metadata, func(error) { close(done) })
	<-done
	return nil
}

func (r *udpDetourTestRouter) RoutePacketConnectionEx(ctx context.Context, conn N.PacketConn, metadata adapter.InboundContext, onClose N.CloseHandlerFunc) {
	r.connections.NewPacketConnection(ctx, r.dialer, conn, metadata, onClose)
}

func TestUDPDetourDeadlineAndCloseDuringDial(t *testing.T) {
	dialStarted := make(chan struct{})
	dialDone := make(chan struct{})
	packetConn := newProxyUDPPacketConn(t.Context(), func(ctx context.Context, _ M.Socksaddr) (net.PacketConn, error) {
		close(dialStarted)
		defer close(dialDone)
		<-ctx.Done()
		return nil, ctx.Err()
	}, func(error) {})
	t.Cleanup(func() { packetConn.Close() })
	remote := netip.MustParseAddrPort("127.0.0.1:12345")
	require.NoError(t, packetConn.SetReadDeadline(time.Now().Add(-time.Second)))
	_, _, err := packetConn.ReadFromUDPAddrPort(make([]byte, 32))
	require.ErrorIs(t, err, os.ErrDeadlineExceeded)
	require.NoError(t, packetConn.SetReadDeadline(time.Time{}))

	writeResult := make(chan error, 1)
	go func() {
		_, err := packetConn.WriteToUDPAddrPort([]byte("probe"), remote)
		writeResult <- err
	}()
	select {
	case <-dialStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("waiting for proxy dial")
	}
	require.NoError(t, packetConn.SetWriteDeadline(time.Now()))
	select {
	case err := <-writeResult:
		require.ErrorIs(t, err, os.ErrDeadlineExceeded)
	case <-time.After(5 * time.Second):
		t.Fatal("write deadline did not unblock packet write")
	}

	readResult := make(chan error, 1)
	go func() {
		_, _, err := packetConn.ReadFromUDPAddrPort(make([]byte, 32))
		readResult <- err
	}()
	require.NoError(t, packetConn.Close())
	select {
	case err := <-readResult:
		require.ErrorIs(t, err, net.ErrClosed)
	case <-time.After(5 * time.Second):
		t.Fatal("close did not unblock packet read")
	}
	select {
	case <-dialDone:
	case <-time.After(5 * time.Second):
		t.Fatal("close did not cancel proxy dial")
	}
}

func TestUDPDetourRecoversAfterDialFailure(t *testing.T) {
	target := listenLoopbackUDP(t)
	var dialAttempts int
	packetConn := newProxyUDPPacketConn(t.Context(), func(ctx context.Context, _ M.Socksaddr) (net.PacketConn, error) {
		dialAttempts++
		if dialAttempts == 1 {
			return nil, os.ErrNotExist
		}
		return (&net.ListenConfig{}).ListenPacket(ctx, "udp4", "127.0.0.1:0")
	}, func(error) {})
	t.Cleanup(func() { packetConn.Close() })
	require.NoError(t, packetConn.SetDeadline(time.Now().Add(5*time.Second)))
	remote := target.LocalAddr().(*net.UDPAddr).AddrPort()
	_, err := packetConn.WriteToUDPAddrPort([]byte("proxy unavailable"), remote)
	require.ErrorIs(t, err, os.ErrNotExist)
	_, err = packetConn.WriteToUDPAddrPort([]byte("waiting to retry"), remote)
	require.ErrorIs(t, err, os.ErrNotExist)
	require.Eventually(t, func() bool {
		_, err := packetConn.WriteToUDPAddrPort([]byte("proxy recovered"), remote)
		return err == nil
	}, 3*time.Second, 50*time.Millisecond)
	packet := make([]byte, 128)
	n, _, err := target.ReadFromUDPAddrPort(packet)
	require.NoError(t, err)
	require.Equal(t, "proxy recovered", string(packet[:n]))
}

func listenLoopbackUDP(t *testing.T) *net.UDPConn {
	t.Helper()
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IP{127, 0, 0, 1}})
	require.NoError(t, err)
	t.Cleanup(func() { conn.Close() })
	require.NoError(t, conn.SetDeadline(time.Now().Add(10*time.Second)))
	return conn
}

func roundTripUDPDetour(t *testing.T, binding nettype.PacketConn, target *net.UDPConn, payload string) netip.AddrPort {
	t.Helper()
	targetAddr := target.LocalAddr().(*net.UDPAddr).AddrPort()
	_, err := binding.WriteToUDPAddrPort([]byte(payload), targetAddr)
	require.NoError(t, err)
	packet := make([]byte, 1500)
	n, source, err := target.ReadFromUDPAddrPort(packet)
	require.NoError(t, err)
	require.Equal(t, payload, string(packet[:n]))
	_, err = target.WriteToUDPAddrPort(packet[:n], source)
	require.NoError(t, err)
	n, remote, err := binding.ReadFromUDPAddrPort(packet)
	require.NoError(t, err)
	require.Equal(t, targetAddr, remote)
	require.Equal(t, payload, string(packet[:n]))
	return source
}
