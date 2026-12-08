//go:build with_tailscale

package tailscale

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"os"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/sagernet/sing-box/adapter"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
	E "github.com/sagernet/sing/common/exceptions"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
	"github.com/sagernet/sing/common/pipe"
	"github.com/sagernet/sing/service"
	"github.com/sagernet/tailscale/envknob"
	"github.com/sagernet/tailscale/feature/buildfeatures"
	"github.com/sagernet/tailscale/types/nettype"

	"golang.org/x/time/rate"
)

func validateUDPDetourOptions(options option.TailscaleEndpointOptions) error {
	switch {
	case !buildfeatures.HasUDPTransport:
		return E.New("Tailscale detour requires Tailscale UDP transport in this build")
	case options.ListenPort != 0:
		return E.New("Tailscale detour cannot be used with a fixed listen_port")
	case options.RelayServerPort != nil || len(options.RelayServerStaticEndpoints) != 0:
		return E.New("Tailscale detour cannot be used with a UDP peer relay server")
	case envknob.Bool("TS_ENABLE_RAW_DISCO"):
		return E.New("Tailscale detour cannot be used with TS_ENABLE_RAW_DISCO")
	default:
		return nil
	}
}

func (t *Endpoint) configureUDPDetour() error {
	outbound, found := service.FromContext[adapter.OutboundManager](t.ctx).Outbound(t.detour)
	if !found {
		return E.New("Tailscale detour outbound not found: ", t.detour)
	}
	listen := func(ctx context.Context, destination M.Socksaddr) (net.PacketConn, error) {
		return listenDetourPacket(ctx, outbound, destination)
	}
	limiter := rate.NewLimiter(rate.Every(10*time.Second), 1)
	t.server.ListenPacketFunc = func(_ context.Context, network, address string) (nettype.PacketConn, error) {
		if network != "udp4" || address != ":0" {
			return nil, errProxyUDPUnsupported
		}
		return newProxyUDPPacketConn(t.ctx, listen, func(err error) {
			if err == nil {
				t.logger.Debug("proxy UDP (IPv4) session opened via outbound[", t.detour, "]")
			} else if limiter.Allow() {
				t.logger.Warn("proxy UDP (IPv4) via outbound[", t.detour, "] failed, DERP fallback available: ", err)
			}
		}), nil
	}
	// The port mapper and netcheck's local IPv6 probe use netns directly.
	// Keep native UDP closed here and retain the existing TCP socket control.
	t.server.ControlFunc = func(network, address string, conn syscall.RawConn) error {
		if strings.HasPrefix(network, "udp") {
			return errProxyUDPUnsupported
		}
		if t.binding.control != nil {
			return t.binding.control(network, address, conn)
		}
		return nil
	}
	t.logger.Info("using proxy UDP (IPv4) for Tailscale peer traffic via outbound[", t.detour, "]")
	return nil
}

func listenDetourPacket(ctx context.Context, outbound adapter.Outbound, destination M.Socksaddr) (net.PacketConn, error) {
	var groups []adapter.OutboundGroup
	for {
		group, isGroup := outbound.(adapter.OutboundGroup)
		if !isGroup {
			break
		}
		groups = append(groups, group)
		outbound = group.Selected(N.NetworkUDP)
		if outbound == nil {
			return nil, E.New("no UDP outbound selected in group[", group.Tag(), "]")
		}
	}
	if !slices.Contains(outbound.Network(), N.NetworkUDP) {
		return nil, E.New("outbound[", outbound.Tag(), "] does not support UDP")
	}
	listener, supported := outbound.(interface {
		ListenUnboundPacket(context.Context, M.Socksaddr) (net.PacketConn, error)
	})
	if !supported {
		return nil, E.New("outbound[", outbound.Tag(), "] does not support multi-destination UDP")
	}
	conn, err := listener.ListenUnboundPacket(ctx, destination)
	if err != nil || len(groups) == 0 {
		return conn, err
	}
	var detach []func()
	for _, group := range groups {
		detach = append(detach, group.AttachConnection(conn))
	}
	return &detourPacketSession{PacketConn: conn, detach: sync.OnceFunc(func() {
		for _, remove := range detach {
			remove()
		}
	})}, nil
}

type detourPacketSession struct {
	net.PacketConn
	detach func()
}

func (c *detourPacketSession) Close() error {
	c.detach()
	return c.PacketConn.Close()
}

var errProxyUDPUnsupported = errors.New("Tailscale UDP detour only provides the IPv4 magicsock binding")

var _ nettype.PacketConn = (*proxyUDPPacketConn)(nil)

type proxyUDPPacketConn struct {
	ctx    context.Context
	cancel context.CancelFunc
	listen func(context.Context, M.Socksaddr) (net.PacketConn, error)
	report func(error)

	// Shadowsocks packet transports can keep mutable state per direction.
	readAccess  sync.Mutex
	writeAccess sync.Mutex

	access        sync.Mutex
	changed       chan struct{}
	session       net.PacketConn
	dialing       bool
	retryAt       time.Time
	lastError     error
	readDeadline  time.Time
	writeDeadline time.Time
	deadlineTimer *time.Timer
	readUntil     pipe.Deadline
	writeUntil    pipe.Deadline
}

func newProxyUDPPacketConn(ctx context.Context, listen func(context.Context, M.Socksaddr) (net.PacketConn, error), report func(error)) *proxyUDPPacketConn {
	ctx, cancel := context.WithCancel(ctx)
	return &proxyUDPPacketConn{
		ctx:        ctx,
		cancel:     cancel,
		listen:     listen,
		report:     report,
		changed:    make(chan struct{}),
		readUntil:  pipe.MakeDeadline(),
		writeUntil: pipe.MakeDeadline(),
	}
}

func (c *proxyUDPPacketConn) waitSession(deadline *pipe.Deadline, destination netip.AddrPort) (net.PacketConn, error) {
	for {
		until := deadline.Wait()
		select {
		case <-c.ctx.Done():
			return nil, net.ErrClosed
		case <-until:
			return nil, os.ErrDeadlineExceeded
		default:
		}
		c.access.Lock()
		if c.session != nil {
			session := c.session
			c.access.Unlock()
			return session, nil
		}
		if destination.IsValid() && !c.dialing {
			if time.Now().Before(c.retryAt) {
				err := c.lastError
				c.access.Unlock()
				return nil, err
			}
			c.dialing = true
			go c.openSession(M.SocksaddrFromNetIP(destination))
		}
		changed := c.changed
		c.access.Unlock()
		select {
		case <-changed:
		case <-until:
			return nil, os.ErrDeadlineExceeded
		case <-c.ctx.Done():
			return nil, net.ErrClosed
		}
	}
}

func (c *proxyUDPPacketConn) openSession(destination M.Socksaddr) {
	ctx, cancel := context.WithTimeout(c.ctx, C.TCPTimeout)
	defer cancel()
	session, err := c.listen(ctx, destination)
	c.access.Lock()
	c.dialing = false
	if c.ctx.Err() != nil {
		c.access.Unlock()
		if session != nil {
			session.Close()
		}
		return
	}
	if err == nil {
		err = c.applyDeadlines(session)
	}
	if err == nil {
		c.session = session
	} else {
		c.retryAt = time.Now().Add(time.Second)
		c.lastError = err
	}
	close(c.changed)
	c.changed = make(chan struct{})
	c.access.Unlock()
	if err != nil && session != nil {
		session.Close()
	}
	c.report(err)
}

func timeoutError(err error) bool {
	if errors.Is(err, os.ErrDeadlineExceeded) {
		return true
	}
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}

func (c *proxyUDPPacketConn) resetSession(session net.PacketConn, err error) {
	if timeoutError(err) {
		return
	}
	c.access.Lock()
	if c.session != session {
		c.access.Unlock()
		return
	}
	c.session = nil
	if c.deadlineTimer != nil {
		c.deadlineTimer.Stop()
		c.deadlineTimer = nil
	}
	if !errors.Is(err, os.ErrDeadlineExceeded) {
		c.retryAt = time.Now().Add(time.Second)
		c.lastError = err
	}
	c.access.Unlock()
	session.Close()
	c.report(err)
}

// applyDeadlines is called with access held. Some stream transports, such as
// h2mux, have no native deadlines. Close their session on timeout to unblock I/O.
func (c *proxyUDPPacketConn) applyDeadlines(session net.PacketConn) error {
	readErr := session.SetReadDeadline(c.readDeadline)
	writeErr := session.SetWriteDeadline(c.writeDeadline)
	var expires time.Time
	if errors.Is(readErr, os.ErrInvalid) {
		readErr = nil
		expires = c.readDeadline
	}
	if errors.Is(writeErr, os.ErrInvalid) {
		writeErr = nil
		if !c.writeDeadline.IsZero() && (expires.IsZero() || c.writeDeadline.Before(expires)) {
			expires = c.writeDeadline
		}
	}
	if c.deadlineTimer != nil {
		c.deadlineTimer.Stop()
		c.deadlineTimer = nil
	}
	if err := errors.Join(readErr, writeErr); err != nil {
		return err
	}
	if !expires.IsZero() {
		var timer *time.Timer
		timer = time.AfterFunc(time.Until(expires), func() {
			c.access.Lock()
			if c.deadlineTimer != timer {
				c.access.Unlock()
				return
			}
			c.deadlineTimer = nil
			c.session = nil
			c.access.Unlock()
			session.Close()
		})
		c.deadlineTimer = timer
	}
	return nil
}

func (c *proxyUDPPacketConn) ReadFromUDPAddrPort(p []byte) (int, netip.AddrPort, error) {
	for {
		session, err := c.waitSession(&c.readUntil, netip.AddrPort{})
		if err != nil {
			return 0, netip.AddrPort{}, err
		}
		c.readAccess.Lock()
		n, addr, err := session.ReadFrom(p)
		c.readAccess.Unlock()
		if err != nil {
			c.resetSession(session, err)
			if errors.Is(err, os.ErrDeadlineExceeded) {
				return 0, netip.AddrPort{}, err
			}
			continue
		}
		remote := M.SocksaddrFromNet(addr).Unwrap().AddrPort()
		if remote.Addr().Is4() && remote.Port() != 0 {
			return n, remote, nil
		}
	}
}

func (c *proxyUDPPacketConn) WriteToUDPAddrPort(p []byte, addr netip.AddrPort) (int, error) {
	if !addr.Addr().Is4() || addr.Port() == 0 {
		return 0, errProxyUDPUnsupported
	}
	session, err := c.waitSession(&c.writeUntil, addr)
	if err != nil {
		return 0, err
	}
	c.writeAccess.Lock()
	n, err := session.WriteTo(p, net.UDPAddrFromAddrPort(addr))
	c.writeAccess.Unlock()
	if err != nil {
		c.access.Lock()
		deadline := c.writeDeadline
		c.access.Unlock()
		if timeoutError(err) || !deadline.IsZero() && !time.Now().Before(deadline) {
			err = os.ErrDeadlineExceeded
		}
		c.resetSession(session, err)
	}
	return n, err
}

func (c *proxyUDPPacketConn) LocalAddr() net.Addr {
	// There is no local UDP port to publish or map. The empty IP also keeps
	// magicsock from synthesizing endpoints from the host interfaces. The
	// relay server rejects this address because it has no bound IP.
	return &net.UDPAddr{}
}

func (c *proxyUDPPacketConn) SetDeadline(deadline time.Time) error {
	return c.setDeadline(deadline, true, true)
}

func (c *proxyUDPPacketConn) SetReadDeadline(deadline time.Time) error {
	return c.setDeadline(deadline, true, false)
}

func (c *proxyUDPPacketConn) SetWriteDeadline(deadline time.Time) error {
	return c.setDeadline(deadline, false, true)
}

func (c *proxyUDPPacketConn) setDeadline(deadline time.Time, read, write bool) error {
	c.access.Lock()
	defer c.access.Unlock()
	if c.ctx.Err() != nil {
		return net.ErrClosed
	}
	if read {
		c.readDeadline = deadline
		c.readUntil.Set(deadline)
	}
	if write {
		c.writeDeadline = deadline
		c.writeUntil.Set(deadline)
	}
	if c.session != nil {
		return c.applyDeadlines(c.session)
	}
	return nil
}

func (c *proxyUDPPacketConn) Close() error {
	c.cancel()
	c.access.Lock()
	session := c.session
	c.session = nil
	if c.deadlineTimer != nil {
		c.deadlineTimer.Stop()
		c.deadlineTimer = nil
	}
	c.readUntil.Set(time.Time{})
	c.writeUntil.Set(time.Time{})
	c.access.Unlock()
	if session != nil {
		return session.Close()
	}
	return nil
}
