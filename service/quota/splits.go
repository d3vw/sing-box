package quota

import (
	"sort"
	"sync/atomic"
	"time"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/option"
	R "github.com/sagernet/sing-box/route/rule"
	E "github.com/sagernet/sing/common/exceptions"
)

// The outbound tab shows a member how their traffic splits: the groups the
// server's admin names (AI, YouTube, ...) by their rule-sets, how much each
// carried today and which outbounds it left through. The groups only label
// connections; where they go is the route rules' pick, unless the member
// chose an outbound for the group (see splitChoice).

// splitHostLimit bounds the recent hosts kept per group.
const splitHostLimit = 6

type splitGroup struct {
	id        string
	name      string
	icon      string
	outbounds []string
	item      *R.RuleSetItem
}

// splitClassifier puts a connection in the first group whose rule-sets
// match it, or in none ("").
type splitClassifier struct {
	groups []splitGroup
}

func newSplitClassifier(router adapter.Router, options []option.QuotaSplitGroup) (*splitClassifier, error) {
	if len(options) == 0 {
		return nil, nil
	}
	classifier := &splitClassifier{}
	seen := make(map[string]bool)
	for i, group := range options {
		if group.ID == "" {
			return nil, E.New("split_groups[", i, "]: missing id")
		}
		if seen[group.ID] {
			return nil, E.New("split_groups[", i, "]: duplicate id ", group.ID)
		}
		seen[group.ID] = true
		if len(group.RuleSet) == 0 {
			return nil, E.New("split_groups[", i, "]: missing rule_set")
		}
		name := group.Name
		if name == "" {
			name = group.ID
		}
		classifier.groups = append(classifier.groups, splitGroup{
			id:        group.ID,
			name:      name,
			icon:      group.Icon,
			outbounds: group.Outbounds,
			item:      R.NewRuleSetItem(router, group.RuleSet, false, false),
		})
	}
	return classifier, nil
}

// start looks up the rule-sets and holds a reference to each, so the
// router keeps their rules after start even when no route rule uses them.
func (c *splitClassifier) start() error {
	for _, group := range c.groups {
		if err := group.item.Start(); err != nil {
			c.close()
			return E.Cause(err, "split group ", group.id)
		}
	}
	return nil
}

func (c *splitClassifier) group(id string) *splitGroup {
	if c == nil {
		return nil
	}
	for i := range c.groups {
		if c.groups[i].id == id {
			return &c.groups[i]
		}
	}
	return nil
}

func (c *splitClassifier) close() {
	for _, group := range c.groups {
		_ = group.item.Close()
	}
}

// classify matches a copy of the metadata, so the route's rule cache is
// left as it was.
func (c *splitClassifier) classify(metadata adapter.InboundContext) string {
	if c == nil {
		return ""
	}
	for _, group := range c.groups {
		metadata.ResetRuleCache()
		if group.item.Match(&metadata) {
			return group.id
		}
	}
	return ""
}

// splitStat is one group's traffic of one user today. The byte counters
// are counted into directly; the rest is guarded by the store's lock.
type splitStat struct {
	upload    atomic.Int64
	download  atomic.Int64
	conns     int64
	outbounds map[string]int64
	hosts     []string
}

// splitDay is the Beijing date the stats count from.
func splitDay(now time.Time) string {
	return now.In(quotaLocation).Format(time.DateOnly)
}

// splitFor returns the user's stat for a group today, after counting a
// connection to host through outbound into it. Called with s.access held.
func (u *userConns) splitFor(day, group, outbound, host string) *splitStat {
	if u.splitDay != day {
		u.splitDay = day
		u.splits = make(map[string]*splitStat)
	}
	stat := u.splits[group]
	if stat == nil {
		stat = &splitStat{outbounds: make(map[string]int64)}
		u.splits[group] = stat
	}
	stat.conns++
	stat.outbounds[outbound]++
	if host != "" {
		hosts := make([]string, 0, splitHostLimit)
		hosts = append(hosts, host)
		for _, h := range stat.hosts {
			if h != host && len(hosts) < splitHostLimit {
				hosts = append(hosts, h)
			}
		}
		stat.hosts = hosts
	}
	return stat
}

type SplitOutbound struct {
	Tag   string `json:"tag"`
	Conns int64  `json:"conns"`
	// Node is set when the outbound is the member's own node.
	Node bool `json:"node,omitempty"`
}

// SplitStat is one group's traffic today; ID "" is everything no group
// matched.
type SplitStat struct {
	ID        string          `json:"id"`
	Name      string          `json:"name,omitempty"`
	Icon      string          `json:"icon,omitempty"`
	Upload    int64           `json:"upload"`
	Download  int64           `json:"download"`
	Conns     int64           `json:"conns"`
	Active    int             `json:"active"`
	Outbounds []SplitOutbound `json:"outbounds"`
	Hosts     []string        `json:"hosts"`
	// Options are the server outbounds the member may pick for the group,
	// and Choice what they picked (see splitChoice); empty for the default.
	Options []string `json:"options,omitempty"`
	Choice  string   `json:"choice,omitempty"`
}

// splits returns the user's stats today by group ID.
func (s *connStore) splits(key UserKey, now time.Time) map[string]SplitStat {
	result := make(map[string]SplitStat)
	day := splitDay(now)
	s.access.Lock()
	defer s.access.Unlock()
	u := s.users[key]
	if u == nil {
		return result
	}
	active := make(map[string]int)
	for c := range u.active {
		if !c.hidden {
			active[c.record.Group]++
		}
	}
	if u.splitDay == day {
		for id, stat := range u.splits {
			view := SplitStat{
				ID:       id,
				Upload:   stat.upload.Load(),
				Download: stat.download.Load(),
				Conns:    stat.conns,
				Hosts:    append([]string{}, stat.hosts...),
			}
			for tag, n := range stat.outbounds {
				view.Outbounds = append(view.Outbounds, SplitOutbound{Tag: tag, Conns: n})
			}
			sort.Slice(view.Outbounds, func(i, j int) bool {
				if view.Outbounds[i].Conns != view.Outbounds[j].Conns {
					return view.Outbounds[i].Conns > view.Outbounds[j].Conns
				}
				return view.Outbounds[i].Tag < view.Outbounds[j].Tag
			})
			result[id] = view
		}
	}
	for id, n := range active {
		view := result[id]
		view.ID = id
		view.Active = n
		result[id] = view
	}
	return result
}

// SplitsView is the outbound tab's split groups: the configured ones in
// order, then the rest ("").
type SplitsView struct {
	Day    string      `json:"day"`
	Groups []SplitStat `json:"groups"`
	// Choosable is set when members may pick outbounds for the groups.
	Choosable bool `json:"choosable,omitempty"`
}

func (m *Manager) SetSplitClassifier(classifier *splitClassifier) {
	m.splitter.Store(classifier)
}

func (m *Manager) UserSplits(inboundTag, userName, nodeTag string) (SplitsView, bool) {
	state := m.trafficState(inboundTag, userName)
	if state == nil {
		return SplitsView{}, false
	}
	now := time.Now()
	stats := m.conns.splits(state.Key, now)
	view := SplitsView{Day: splitDay(now)}
	add := func(id, name, icon string, options []string) {
		stat := stats[id]
		stat.ID, stat.Name, stat.Icon, stat.Options = id, name, icon, options
		if stat.Outbounds == nil {
			stat.Outbounds = []SplitOutbound{}
		}
		if stat.Hosts == nil {
			stat.Hosts = []string{}
		}
		for i := range stat.Outbounds {
			stat.Outbounds[i].Node = nodeTag != "" && stat.Outbounds[i].Tag == nodeTag
		}
		view.Groups = append(view.Groups, stat)
	}
	if classifier := m.splitter.Load(); classifier != nil {
		for _, group := range classifier.groups {
			add(group.id, group.name, group.icon, group.outbounds)
		}
	}
	add("", "", "", nil)
	return view, true
}

// SplitLookup is which group a host falls in, and where that group's
// traffic went today.
type SplitLookup struct {
	Host  string `json:"host"`
	Group string `json:"group"`
	// Outbounds are where the group's connections went today, most used
	// first; empty when none went yet.
	Outbounds []SplitOutbound `json:"outbounds"`
	Choice    string          `json:"choice,omitempty"`
}

func (m *Manager) LookupSplit(inboundTag, userName, nodeTag string, metadata adapter.InboundContext) (SplitLookup, bool) {
	view, ok := m.UserSplits(inboundTag, userName, nodeTag)
	if !ok {
		return SplitLookup{}, false
	}
	lookup := SplitLookup{Group: m.splitter.Load().classify(metadata), Outbounds: []SplitOutbound{}}
	for _, group := range view.Groups {
		if group.ID == lookup.Group {
			lookup.Outbounds = group.Outbounds
		}
	}
	return lookup, true
}
