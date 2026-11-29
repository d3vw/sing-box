package quota

import (
	"context"
	"io"
	"net"
	"testing"

	"github.com/sagernet/sing-box/adapter"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing-box/option"
	R "github.com/sagernet/sing-box/route/rule"
	"github.com/sagernet/sing/common/json/badoption"
	M "github.com/sagernet/sing/common/metadata"
)

// ruleSetRouter is a router that only knows its rule-sets.
type ruleSetRouter struct {
	adapter.Router
	sets map[string]adapter.RuleSet
}

func (r *ruleSetRouter) RuleSet(tag string) (adapter.RuleSet, bool) {
	set, ok := r.sets[tag]
	return set, ok
}

func inlineSuffixSet(t *testing.T, tag string, suffixes ...string) adapter.RuleSet {
	t.Helper()
	set, err := R.NewLocalRuleSet(context.Background(), log.NewNOPFactory().Logger(), tag, option.RuleSet{
		Type: C.RuleSetTypeInline,
		Tag:  []string{tag},
		InlineOptions: option.PlainRuleSet{Rules: []option.HeadlessRule{{
			Type:           C.RuleTypeDefault,
			DefaultOptions: option.DefaultHeadlessRule{DomainSuffix: badoption.Listable[string](suffixes)},
		}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return set
}

func newSplitTestManager(t *testing.T) (*Manager, *splitClassifier) {
	t.Helper()
	router := &ruleSetRouter{sets: map[string]adapter.RuleSet{
		"geosite-openai":  inlineSuffixSet(t, "geosite-openai", "openai.com", "chatgpt.com"),
		"geosite-claude":  inlineSuffixSet(t, "geosite-claude", "claude.ai"),
		"geosite-youtube": inlineSuffixSet(t, "geosite-youtube", "youtube.com", "googlevideo.com"),
	}}
	classifier, err := newSplitClassifier(router, []option.QuotaSplitGroup{
		{ID: "ai", Name: "AI", Icon: "ai", RuleSet: []string{"geosite-openai", "geosite-claude"}},
		{ID: "youtube", Name: "YouTube", RuleSet: []string{"geosite-youtube"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := classifier.start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(classifier.close)
	// The router drops the rules of rule-sets nothing holds after start;
	// the classifier holds them.
	for _, set := range router.sets {
		set.Cleanup()
	}
	m := newConnTestManager()
	m.SetSplitClassifier(classifier)
	return m, classifier
}

type fakeOutbound struct {
	adapter.Outbound
	tag, typ string
}

func (o fakeOutbound) Tag() string  { return o.tag }
func (o fakeOutbound) Type() string { return o.typ }

func routeVia(t *testing.T, m *Manager, user, host, outbound string) (net.Conn, net.Conn) {
	t.Helper()
	client, server := net.Pipe()
	t.Cleanup(func() { client.Close(); server.Close() })
	metadata := adapter.InboundContext{Inbound: "ss-in", User: user, Domain: host, Destination: M.ParseSocksaddrHostPort(host, 443)}
	return client, m.RoutedConnection(context.Background(), server, metadata, nil, fakeOutbound{tag: outbound, typ: C.TypeDirect})
}

func groupOf(t *testing.T, view SplitsView, id string) SplitStat {
	t.Helper()
	for _, g := range view.Groups {
		if g.ID == id {
			return g
		}
	}
	t.Fatalf("no group %q in %+v", id, view)
	return SplitStat{}
}

func TestSplitsGroupConnections(t *testing.T) {
	m, _ := newSplitTestManager(t)
	client, conn := routeVia(t, m, "bob", "api.openai.com", "us-ai")
	routeVia(t, m, "bob", "claude.ai", "us-ai")
	routeVia(t, m, "bob", "rr1.googlevideo.com", "hk")
	routeVia(t, m, "bob", "example.com", "direct")
	routeVia(t, m, "alice", "chatgpt.com", "jp")

	go io.ReadFull(client, make([]byte, 5))
	if _, err := conn.Write([]byte("hello")); err != nil {
		t.Fatal(err)
	}

	view, ok := m.UserSplits("ss-in", "bob", "")
	if !ok {
		t.Fatal("bob not found")
	}
	if len(view.Groups) != 3 || view.Groups[0].ID != "ai" || view.Groups[1].ID != "youtube" || view.Groups[2].ID != "" {
		t.Fatalf("groups = %+v, want ai, youtube, then the rest", view.Groups)
	}
	ai := groupOf(t, view, "ai")
	if ai.Name != "AI" || ai.Icon != "ai" || ai.Conns != 2 || ai.Active != 2 || ai.Download != 5 {
		t.Fatalf("ai = %+v", ai)
	}
	if len(ai.Outbounds) != 1 || ai.Outbounds[0] != (SplitOutbound{Tag: "us-ai", Conns: 2}) {
		t.Fatalf("ai outbounds = %+v, want us-ai only (alice's are hers)", ai.Outbounds)
	}
	if len(ai.Hosts) != 2 || ai.Hosts[0] != "claude.ai" || ai.Hosts[1] != "api.openai.com" {
		t.Fatalf("ai hosts = %v, want the newest first", ai.Hosts)
	}
	if yt := groupOf(t, view, "youtube"); yt.Conns != 1 || yt.Outbounds[0].Tag != "hk" {
		t.Fatalf("youtube = %+v", yt)
	}
	if rest := groupOf(t, view, ""); rest.Conns != 1 || rest.Outbounds[0].Tag != "direct" {
		t.Fatalf("the rest = %+v", rest)
	}

	snapshot, _ := m.UserConnections("ss-in", "bob")
	groups := map[string]string{}
	for _, record := range snapshot.Active {
		groups[record.Host] = record.Group
	}
	if groups["api.openai.com"] != "ai" || groups["rr1.googlevideo.com"] != "youtube" || groups["example.com"] != "" {
		t.Fatalf("connection groups = %v", groups)
	}

	// Closing keeps today's totals; only the active count drops.
	conn.Close()
	ai = groupOf(t, mustSplits(t, m, "bob"), "ai")
	if ai.Conns != 2 || ai.Active != 1 || ai.Download != 5 {
		t.Fatalf("ai after a close = %+v", ai)
	}
}

func mustSplits(t *testing.T, m *Manager, user string) SplitsView {
	t.Helper()
	view, ok := m.UserSplits("ss-in", user, "")
	if !ok {
		t.Fatal(user, " not found")
	}
	return view
}

func TestSplitsMarkMemberNode(t *testing.T) {
	m, _ := newSplitTestManager(t)
	routeVia(t, m, "bob", "youtube.com", "My HK")
	view, _ := m.UserSplits("ss-in", "bob", "My HK")
	if yt := groupOf(t, view, "youtube"); len(yt.Outbounds) != 1 || !yt.Outbounds[0].Node {
		t.Fatalf("youtube outbounds = %+v, want the member's node marked", yt.Outbounds)
	}
}

func TestSplitsHideHiddenConnections(t *testing.T) {
	m, _ := newSplitTestManager(t)
	client, server := net.Pipe()
	t.Cleanup(func() { client.Close(); server.Close() })
	metadata := adapter.InboundContext{Inbound: "ss-in", User: "bob", Destination: M.ParseSocksaddrHostPort("1.1.1.1", 53)}
	m.RoutedConnection(context.Background(), server, metadata, nil, fakeOutbound{tag: "dns-out", typ: C.TypeDNS})
	for _, g := range mustSplits(t, m, "bob").Groups {
		if g.Conns != 0 || g.Active != 0 {
			t.Fatalf("group %q = %+v, want DNS left out", g.ID, g)
		}
	}
}

func TestSplitsWithoutGroups(t *testing.T) {
	m := newConnTestManager()
	routeVia(t, m, "bob", "chatgpt.com", "direct")
	view := mustSplits(t, m, "bob")
	if len(view.Groups) != 1 || view.Groups[0].ID != "" || view.Groups[0].Conns != 1 {
		t.Fatalf("groups = %+v, want only the rest", view.Groups)
	}
}

func TestSplitsResetDaily(t *testing.T) {
	m, _ := newSplitTestManager(t)
	routeVia(t, m, "bob", "chatgpt.com", "us-ai")
	m.conns.access.Lock()
	m.conns.users[UserKey{InboundTag: "ss-in", UserName: "bob"}].splitDay = "2000-01-01"
	m.conns.access.Unlock()
	ai := groupOf(t, mustSplits(t, m, "bob"), "ai")
	if ai.Conns != 0 || ai.Download != 0 || ai.Active != 1 {
		t.Fatalf("ai on a new day = %+v, want no totals but still the open connection", ai)
	}
	routeVia(t, m, "bob", "claude.ai", "us-ai")
	if ai = groupOf(t, mustSplits(t, m, "bob"), "ai"); ai.Conns != 1 || ai.Active != 2 {
		t.Fatalf("ai after a new connection = %+v", ai)
	}
}

func TestSplitLookup(t *testing.T) {
	m, _ := newSplitTestManager(t)
	routeVia(t, m, "bob", "chatgpt.com", "us-ai")
	lookup := func(host string) SplitLookup {
		t.Helper()
		metadata := adapter.InboundContext{Inbound: "ss-in", User: "bob", Domain: host, Destination: M.ParseSocksaddrHostPort(host, 443)}
		l, ok := m.LookupSplit("ss-in", "bob", "", metadata)
		if !ok {
			t.Fatal("bob not found")
		}
		return l
	}
	if l := lookup("www.openai.com"); l.Group != "ai" || len(l.Outbounds) != 1 || l.Outbounds[0].Tag != "us-ai" {
		t.Fatalf("openai = %+v", l)
	}
	if l := lookup("youtube.com"); l.Group != "youtube" || len(l.Outbounds) != 0 {
		t.Fatalf("youtube = %+v, want no outbound seen yet", l)
	}
	if l := lookup("example.com"); l.Group != "" {
		t.Fatalf("example.com = %+v", l)
	}
}

func TestSplitClassifierOptions(t *testing.T) {
	router := &ruleSetRouter{sets: map[string]adapter.RuleSet{"a": inlineSuffixSet(t, "a", "a.com")}}
	for name, groups := range map[string][]option.QuotaSplitGroup{
		"missing id":       {{RuleSet: []string{"a"}}},
		"duplicate id":     {{ID: "x", RuleSet: []string{"a"}}, {ID: "x", RuleSet: []string{"a"}}},
		"missing rule_set": {{ID: "x"}},
	} {
		if _, err := newSplitClassifier(router, groups); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	classifier, err := newSplitClassifier(router, []option.QuotaSplitGroup{{ID: "x", RuleSet: []string{"a", "nope"}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := classifier.start(); err == nil {
		t.Error("unknown rule-set: no error at start")
	}
	if classifier, _ := newSplitClassifier(router, nil); classifier != nil {
		t.Error("no groups: want no classifier")
	}
}

func TestLookupHost(t *testing.T) {
	for in, want := range map[string]string{
		"chatgpt.com":                     "chatgpt.com",
		"  ChatGPT.com. ":                 "chatgpt.com",
		"https://www.youtube.com/watch?v": "www.youtube.com",
		"claude.ai:443":                   "claude.ai",
		"1.1.1.1":                         "1.1.1.1",
		"[2606:4700::1111]:443":           "2606:4700::1111",
	} {
		if got, ok := lookupHost(in); !ok || got != want {
			t.Errorf("lookupHost(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
	for _, in := range []string{"", "localhost", "a b.com", "http://"} {
		if got, ok := lookupHost(in); ok {
			t.Errorf("lookupHost(%q) = %q, want rejected", in, got)
		}
	}
}
