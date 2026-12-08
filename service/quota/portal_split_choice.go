package quota

import (
	"net"
	"net/http"
	"slices"

	"github.com/sagernet/sing-box/adapter"
)

// A member may pick, per split group, where the group's traffic goes out:
//
//   - nothing (the default): the route rules' pick, or the member's node
//     in use, as for any other traffic;
//   - splitChoiceServer: the route rules' pick even with a node in use, so
//     the group keeps the server's routing;
//   - one of the server outbounds the group's outbounds option lists.
//
// The picks live with the member's nodes and apply to new connections;
// a change closes the group's open ones so they reconnect.

const (
	splitChoiceServer = "@server"
	splitsChoosePath  = "/outbound/splits/choose"
)

// splitChoices returns the member's picks by group ID, nil for none. The
// map is never changed once stored.
func (h *portalOutbound) splitChoices(inboundTag, userName string) map[string]string {
	if val, ok := h.splitPicks.Load(liveOutboundKey(inboundTag, userName)); ok {
		return val.(map[string]string)
	}
	return nil
}

func (h *portalOutbound) storeSplitChoices(inboundTag, userName string, choices map[string]string) {
	key := liveOutboundKey(inboundTag, userName)
	if len(choices) == 0 {
		h.splitPicks.Delete(key)
		return
	}
	h.splitPicks.Store(key, choices)
}

// validSplitChoice reports whether a member may pick choice for group.
func (h *portalOutbound) validSplitChoice(group, choice string) bool {
	g := h.splitter.group(group)
	if g == nil {
		return false
	}
	return choice == "" || choice == splitChoiceServer || slices.Contains(g.outbounds, choice)
}

// chosenOutbound is the outbound the member picked for the connection's
// group: the route rules' pick for splitChoiceServer, nil when they picked
// nothing that applies.
func (h *portalOutbound) chosenOutbound(metadata *adapter.InboundContext, outbound adapter.Outbound) adapter.Outbound {
	choices := h.splitChoices(metadata.Inbound, metadata.User)
	if choices == nil || h.splitter == nil {
		return nil
	}
	group := h.splitter.classify(*metadata)
	choice := choices[group]
	if choice == "" || !h.validSplitChoice(group, choice) {
		return nil
	}
	if choice == splitChoiceServer {
		return outbound
	}
	if h.outboundManager == nil {
		return nil
	}
	if chosen, ok := h.outboundManager.Outbound(choice); ok {
		return chosen
	}
	return nil
}

// checkSplitOutbounds drops the group outbounds the server doesn't have,
// so a typo leaves the group with fewer picks instead of stopping the box.
func (h *portalOutbound) checkSplitOutbounds() {
	if h.splitter == nil || h.outboundManager == nil {
		return
	}
	for i := range h.splitter.groups {
		g := &h.splitter.groups[i]
		var kept []string
		for _, tag := range g.outbounds {
			if _, ok := h.outboundManager.Outbound(tag); ok {
				kept = append(kept, tag)
			} else if h.logger != nil {
				h.logger.Error("quota-portal: split group ", g.id, ": no outbound ", tag)
			}
		}
		g.outbounds = kept
	}
}

// withSplitChoices adds the member's picks to their splits.
func (h *portalOutbound) withSplitChoices(view SplitsView, inboundTag, userName string) SplitsView {
	view.Choosable = h.memberOutboundConfigDirectory != "" && h.splitter != nil
	choices := h.splitChoices(inboundTag, userName)
	for i := range view.Groups {
		if choice := choices[view.Groups[i].ID]; h.validSplitChoice(view.Groups[i].ID, choice) {
			view.Groups[i].Choice = choice
		}
	}
	return view
}

func (h *portalOutbound) handleSplitChoose(conn net.Conn, req *http.Request, inboundTag, userName string) {
	if h.memberOutboundConfigDirectory == "" || h.splitter == nil {
		h.writeJSON(conn, http.StatusForbidden, map[string]string{"error": "Forbidden"})
		return
	}
	if h.manager.userState(inboundTag, userName) == nil {
		h.writeJSON(conn, http.StatusNotFound, map[string]string{"error": "User not found"})
		return
	}
	if err := req.ParseForm(); err != nil {
		h.writeJSON(conn, http.StatusBadRequest, map[string]string{"error": "Bad request"})
		return
	}
	group, choice := req.Form.Get("group"), req.Form.Get("choice")
	if !h.validSplitChoice(group, choice) {
		h.writeJSON(conn, http.StatusBadRequest, map[string]string{"error": "Bad choice"})
		return
	}
	h.profilesAccess.Lock()
	profiles, err := readMemberProfiles(h.memberOutboundConfigDirectory, inboundTag, userName)
	if err != nil {
		h.profilesAccess.Unlock()
		h.writeJSON(conn, http.StatusInternalServerError, map[string]string{"error": "Failed to read nodes: " + err.Error()})
		return
	}
	choices := make(map[string]string, len(profiles.Splits)+1)
	for id, c := range profiles.Splits {
		if id != group && h.validSplitChoice(id, c) && c != "" {
			choices[id] = c
		}
	}
	if choice != "" {
		choices[group] = choice
	}
	profiles.Splits = choices
	if len(choices) == 0 {
		profiles.Splits = nil
	}
	if err := writeMemberProfiles(h.memberOutboundConfigDirectory, profiles); err != nil {
		h.profilesAccess.Unlock()
		h.writeJSON(conn, http.StatusInternalServerError, map[string]string{"error": "Failed to save: " + err.Error()})
		return
	}
	h.storeSplitChoices(inboundTag, userName, choices)
	h.profilesAccess.Unlock()
	closed := h.manager.CloseUserGroupConnections(inboundTag, userName, group)
	if h.logger != nil {
		h.logger.Info("quota-portal: ", inboundTag, "/", userName, " sends split group ", group, " via ", choiceLabel(choice), "; closed ", closed, " connections")
	}
	nodeTag, _ := h.liveOutboundTag(inboundTag, userName)
	view, _ := h.manager.UserSplits(inboundTag, userName, nodeTag)
	h.writeJSON(conn, http.StatusOK, h.withSplitChoices(view, inboundTag, userName))
}

func choiceLabel(choice string) string {
	if choice == "" {
		return "the default"
	}
	return choice
}
