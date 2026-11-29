package quota

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/sagernet/sing-box/adapter"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
	M "github.com/sagernet/sing/common/metadata"
)

// tagOutbounds is an outbound manager that only looks outbounds up.
type tagOutbounds struct {
	adapter.OutboundManager
	byTag map[string]adapter.Outbound
}

func (m *tagOutbounds) Outbound(tag string) (adapter.Outbound, bool) {
	ob, ok := m.byTag[tag]
	return ob, ok
}

var (
	hkOut  = &typedOutbound{kind: C.TypeShadowsocks, tag: "hk-out"}
	seaOut = &typedOutbound{kind: C.TypeShadowsocks, tag: "sea-out"}
)

func newSplitChoicePortal(t *testing.T) *portalOutbound {
	t.Helper()
	h := newProfilesPortal(t)
	router := &ruleSetRouter{sets: map[string]adapter.RuleSet{
		"openai":  inlineSuffixSet(t, "openai", "openai.com", "chatgpt.com"),
		"youtube": inlineSuffixSet(t, "youtube", "youtube.com"),
	}}
	splitter, err := newSplitClassifier(router, []option.QuotaSplitGroup{
		{ID: "ai", Name: "AI", RuleSet: []string{"openai"}, Outbounds: []string{"hk-out", "sea-out", "gone-out"}},
		{ID: "youtube", RuleSet: []string{"youtube"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := splitter.start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(splitter.close)
	h.splitter = splitter
	h.outboundManager = &tagOutbounds{byTag: map[string]adapter.Outbound{"hk-out": hkOut, "sea-out": seaOut}}
	h.checkSplitOutbounds()
	h.manager.SetSplitClassifier(splitter)
	return h
}

func chooseSplit(t *testing.T, h *portalOutbound, group, choice string) (int, SplitsView) {
	t.Helper()
	form := url.Values{"group": {group}, "choice": {choice}}
	resp, err := portalClient(h, testInboundTag, testUserName).Post("http://portal.test"+splitsChoosePath, "application/x-www-form-urlencoded", strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var view SplitsView
	_ = json.NewDecoder(resp.Body).Decode(&view)
	return resp.StatusCode, view
}

func overrideFor(h *portalOutbound, host string, picked adapter.Outbound) adapter.Outbound {
	metadata := &adapter.InboundContext{Inbound: testInboundTag, User: testUserName, Domain: host, Destination: M.ParseSocksaddrHostPort(host, 443)}
	return h.OverrideOutbound(metadata, picked)
}

func TestSplitChoiceDropsUnknownOutbounds(t *testing.T) {
	h := newSplitChoicePortal(t)
	if got := h.splitter.group("ai").outbounds; len(got) != 2 || got[0] != "hk-out" || got[1] != "sea-out" {
		t.Fatalf("ai outbounds = %v, want gone-out dropped", got)
	}
}

func TestSplitChoiceRoutesGroup(t *testing.T) {
	h := newSplitChoicePortal(t)
	direct := &typedOutbound{kind: C.TypeDirect, tag: "direct-out"}
	status, view := chooseSplit(t, h, "ai", "hk-out")
	if status != http.StatusOK || !view.Choosable {
		t.Fatalf("choose = %d %+v", status, view)
	}
	if ai := groupOf(t, view, "ai"); ai.Choice != "hk-out" || len(ai.Options) != 2 {
		t.Fatalf("ai = %+v", ai)
	}
	if got := overrideFor(h, "api.openai.com", direct); got != hkOut {
		t.Fatalf("ai went via %s, want hk-out", got.Tag())
	}
	if got := overrideFor(h, "youtube.com", direct); got != direct {
		t.Fatalf("youtube went via %s, want the route's pick", got.Tag())
	}
	if got := overrideFor(h, "api.openai.com", &typedOutbound{kind: C.TypeBlock, tag: "block"}); got.Tag() != "block" {
		t.Fatal("a blocked connection was sent out")
	}

	// With a node in use the other groups go through it, and the server's
	// routing can be kept for a group.
	node := &typedOutbound{kind: C.TypeShadowsocks, tag: "node"}
	h.liveOutbounds.Store(liveOutboundKey(testInboundTag, testUserName), node)
	if got := overrideFor(h, "youtube.com", direct); got != node {
		t.Fatalf("youtube with a node went via %s", got.Tag())
	}
	if got := overrideFor(h, "chatgpt.com", direct); got != hkOut {
		t.Fatalf("ai with a node went via %s, want the pick", got.Tag())
	}
	chooseSplit(t, h, "youtube", splitChoiceServer)
	if got := overrideFor(h, "youtube.com", direct); got != direct {
		t.Fatalf("youtube on server routing went via %s", got.Tag())
	}

	// Back to the default.
	chooseSplit(t, h, "ai", "")
	if got := overrideFor(h, "chatgpt.com", direct); got != node {
		t.Fatalf("ai on the default went via %s, want the node", got.Tag())
	}
}

func TestSplitChoiceRejectsBadChoices(t *testing.T) {
	h := newSplitChoicePortal(t)
	for _, form := range [][2]string{{"ai", "gone-out"}, {"ai", "direct-out"}, {"youtube", "hk-out"}, {"", splitChoiceServer}, {"nope", ""}} {
		if status, _ := chooseSplit(t, h, form[0], form[1]); status != http.StatusBadRequest {
			t.Errorf("%v: status %d", form, status)
		}
	}
	h.memberOutboundConfigDirectory = ""
	if status, _ := chooseSplit(t, h, "ai", "hk-out"); status != http.StatusForbidden {
		t.Errorf("without a member directory: status %d", status)
	}
}

func TestSplitChoicePersistsAndKeepsNodes(t *testing.T) {
	h := newSplitChoicePortal(t)
	_, body := postProfiles(t, h, "/save", nodeForm("mine", "x.example"))
	chooseSplit(t, h, "ai", "sea-out")
	postProfiles(t, h, "/activate", url.Values{"id": {body["id"].(string)}})
	profiles, err := readMemberProfiles(h.memberOutboundConfigDirectory, testInboundTag, testUserName)
	if err != nil {
		t.Fatal(err)
	}
	if profiles.Splits["ai"] != "sea-out" || len(profiles.Profiles) != 1 || profiles.Active == "" {
		t.Fatalf("saved = %+v", profiles)
	}

	// A restart loads the picks back.
	again := newSplitChoicePortal(t)
	again.memberOutboundConfigDirectory = h.memberOutboundConfigDirectory
	if err := again.PostStart(); err != nil {
		t.Fatal(err)
	}
	if got := overrideFor(again, "chatgpt.com", &typedOutbound{kind: C.TypeDirect, tag: "direct-out"}); got != seaOut {
		t.Fatalf("after a restart ai went via %s", got.Tag())
	}
}

func TestSplitChoiceClosesOnlyTheGroup(t *testing.T) {
	h := newSplitChoicePortal(t)
	route := func(host string) net.Conn {
		client, server := net.Pipe()
		t.Cleanup(func() { client.Close(); server.Close() })
		metadata := adapter.InboundContext{Inbound: testInboundTag, User: testUserName, Domain: host, Destination: M.ParseSocksaddrHostPort(host, 443)}
		return h.manager.RoutedConnection(context.Background(), server, metadata, nil, &typedOutbound{kind: C.TypeDirect, tag: "direct-out"})
	}
	ai := route("chatgpt.com")
	yt := route("youtube.com")
	chooseSplit(t, h, "ai", "hk-out")
	deadline := time.Now().Add(time.Second)
	for {
		snapshot, _ := h.manager.UserConnections(testInboundTag, testUserName)
		if snapshot.ActiveCount == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("active = %+v, want only youtube left", snapshot.Active)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := ai.Write([]byte("x")); err == nil {
		t.Fatal("the ai connection is still open")
	}
	_ = yt
}
