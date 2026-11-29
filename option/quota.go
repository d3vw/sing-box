package option

import "github.com/sagernet/sing/common/json/badoption"

type QuotaServiceOptions struct {
	ListenOptions
	CachePath            string `json:"cache_path,omitempty"`
	HistoryPath          string `json:"history_path,omitempty"`
	HistoryRetentionDays int    `json:"history_retention_days,omitempty"`
	// ResetDay resets every user's usage monthly on this day (1–31, clamped
	// to the month's last day) at 00:00 Beijing time; 0 never resets.
	ResetDay int `json:"reset_day,omitempty"`
	InboundTLSOptionsContainer

	// SubscriptionServer/Port are the public host/port clients should connect
	// to for each user's ss:// subscription link. Inbounds typically listen
	// on "::" and carry no public address, so the portal needs one
	// configured here to render subscription links/QR codes. SubscriptionPort
	// is optional and overrides every user's own inbound listen_port, for
	// setups where the externally reachable port differs (e.g. NAT/port
	// forwarding); omit it to use each user's inbound listen_port as-is.
	SubscriptionServer string `json:"subscription_server,omitempty"`
	SubscriptionPort   uint16 `json:"subscription_port,omitempty"`
}

type QuotaPortalOutboundOptions struct {
	MemberOutboundConfigDirectory string   `json:"member_outbound_config_directory,omitempty"`
	PortalAddresses               []string `json:"portal_addresses,omitempty"`

	// ConnectivityTestURL is the URL probed through a member's custom
	// Shadowsocks outbound when it is saved or tested. Defaults to
	// https://www.gstatic.com/generate_204, which is unreachable from many
	// mainland-China landing servers; override it with a target the intended
	// landing servers can actually reach (e.g. http://cp.cloudflare.com).
	ConnectivityTestURL string `json:"connectivity_test_url,omitempty"`

	// SplitGroups name the kinds of traffic members see on the portal's
	// outbound tab, such as AI or YouTube. Each connection belongs to the
	// first group whose rule-sets match it, or to none; the groups only
	// label traffic and never change how it is routed.
	SplitGroups []QuotaSplitGroup `json:"split_groups,omitempty"`
}

type QuotaSplitGroup struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Icon names one of the portal's group icons; unknown names get a
	// generic one.
	Icon    string                     `json:"icon,omitempty"`
	RuleSet badoption.Listable[string] `json:"rule_set"`
	// Outbounds are the server outbounds a member may send the group
	// through instead of the route rules' pick.
	Outbounds badoption.Listable[string] `json:"outbounds,omitempty"`
}

// QuotaValidity is a quota user's service period, shown on the portal: it
// runs Validity (month, quarter, half_year or year) from StartDate
// (YYYY-MM-DD, Beijing time).
type QuotaValidity struct {
	StartDate string `json:"start_date,omitempty"`
	Validity  string `json:"validity,omitempty"`
}
