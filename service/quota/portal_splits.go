package quota

import (
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"

	"github.com/sagernet/sing-box/adapter"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
)

// The outbound tab reads the member's split groups at splitsPath, and asks
// which group a host falls in at splitsLookupPath?host=.
const (
	splitsPath       = "/outbound/splits"
	splitsLookupPath = "/outbound/splits/lookup"
)

func (h *portalOutbound) handleSplits(conn net.Conn, req *http.Request, inboundTag, userName string) {
	nodeTag, _ := h.liveOutboundTag(inboundTag, userName)
	if req.URL.Path == splitsPath {
		view, ok := h.manager.UserSplits(inboundTag, userName, nodeTag)
		if !ok {
			h.writeJSON(conn, http.StatusNotFound, map[string]string{"error": "User not found"})
			return
		}
		h.writeJSON(conn, http.StatusOK, h.withSplitChoices(view, inboundTag, userName))
		return
	}
	host, ok := lookupHost(req.URL.Query().Get("host"))
	if !ok {
		h.writeJSON(conn, http.StatusBadRequest, map[string]string{"error": "Bad host"})
		return
	}
	metadata := adapter.InboundContext{Inbound: inboundTag, User: userName, Network: N.NetworkTCP}
	if addr, err := netip.ParseAddr(host); err == nil {
		metadata.Destination = M.SocksaddrFrom(addr, 443)
		metadata.IPVersion = 6
		if addr.Is4() {
			metadata.IPVersion = 4
		}
	} else {
		metadata.Domain = host
		metadata.Destination = M.Socksaddr{Fqdn: host, Port: 443}
	}
	lookup, ok := h.manager.LookupSplit(inboundTag, userName, nodeTag, metadata)
	if !ok {
		h.writeJSON(conn, http.StatusNotFound, map[string]string{"error": "User not found"})
		return
	}
	lookup.Host = host
	if choice := h.splitChoices(inboundTag, userName)[lookup.Group]; h.validSplitChoice(lookup.Group, choice) {
		lookup.Choice = choice
	}
	h.writeJSON(conn, http.StatusOK, lookup)
}

// lookupHost takes the host out of what a member typed: a bare domain or
// address, or a URL.
func lookupHost(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > 2048 {
		return "", false
	}
	if !strings.Contains(s, "://") {
		s = "http://" + s
	}
	u, err := url.Parse(s)
	if err != nil {
		return "", false
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if host == "" || len(host) > 253 || strings.ContainsAny(host, " /\\") {
		return "", false
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		return addr.Unmap().String(), true
	}
	if !strings.Contains(host, ".") {
		return "", false
	}
	return host, true
}
