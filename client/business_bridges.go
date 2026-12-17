package client

import (
	"encoding/json"

	"aim/aim-sdk-core/aim_sdk_callback"
	"aim/aim-sdk-core/event"
)

// rawOrString preserves JSON payloads as structured JSON in the event envelope.
// Legacy callbacks deliver JSON strings; without this they would be double-encoded
// as JSON string values and platforms would have to decode twice.
func rawOrString(payload string) interface{} {
	if payload != "" && json.Valid([]byte(payload)) {
		return json.RawMessage(payload)
	}
	return payload
}

func emitBridgeEvent(bus *event.Bus, category event.Category, typ string, payload interface{}) {
	if bus == nil {
		return
	}
	bus.Emit(event.Event{Category: category, Type: typ, Payload: payload})
}


type friendshipBridge struct {
	bus  *event.Bus
	user aim_sdk_callback.OnFriendshipListener
}

func newFriendshipBridge(bus *event.Bus, user aim_sdk_callback.OnFriendshipListener) *friendshipBridge {
	return &friendshipBridge{bus: bus, user: user}
}

func (b *friendshipBridge) emit(t, payload string) {
	emitBridgeEvent(b.bus, event.CategoryIM, "im.friend."+t, rawOrString(payload))
}

func (b *friendshipBridge) OnFriendApplicationAdded(v string) {
	b.emit("application_added", v)
	if b.user != nil {
		b.user.OnFriendApplicationAdded(v)
	}
}
func (b *friendshipBridge) OnFriendApplicationDeleted(v string) {
	b.emit("application_deleted", v)
	if b.user != nil {
		b.user.OnFriendApplicationDeleted(v)
	}
}
func (b *friendshipBridge) OnFriendApplicationAccepted(v string) {
	b.emit("application_accepted", v)
	if b.user != nil {
		b.user.OnFriendApplicationAccepted(v)
	}
}
func (b *friendshipBridge) OnFriendApplicationRejected(v string) {
	b.emit("application_rejected", v)
	if b.user != nil {
		b.user.OnFriendApplicationRejected(v)
	}
}
func (b *friendshipBridge) OnFriendAdded(v string) {
	b.emit("added", v)
	if b.user != nil {
		b.user.OnFriendAdded(v)
	}
}
func (b *friendshipBridge) OnFriendDeleted(v string) {
	b.emit("deleted", v)
	if b.user != nil {
		b.user.OnFriendDeleted(v)
	}
}
func (b *friendshipBridge) OnFriendInfoChanged(v string) {
	b.emit("info_changed", v)
	if b.user != nil {
		b.user.OnFriendInfoChanged(v)
	}
}
func (b *friendshipBridge) OnBlackAdded(v string) {
	b.emit("black_added", v)
	if b.user != nil {
		b.user.OnBlackAdded(v)
	}
}
func (b *friendshipBridge) OnBlackDeleted(v string) {
	b.emit("black_deleted", v)
	if b.user != nil {
		b.user.OnBlackDeleted(v)
	}
}

type groupBridge struct {
	bus  *event.Bus
	user aim_sdk_callback.OnGroupListener
}

func newGroupBridge(bus *event.Bus, user aim_sdk_callback.OnGroupListener) *groupBridge {
	return &groupBridge{bus: bus, user: user}
}

func (b *groupBridge) emit(t, payload string) {
	emitBridgeEvent(b.bus, event.CategoryIM, "im.group."+t, rawOrString(payload))
}

func (b *groupBridge) OnJoinedGroupAdded(v string) {
	b.emit("joined_added", v)
	if b.user != nil {
		b.user.OnJoinedGroupAdded(v)
	}
}
func (b *groupBridge) OnJoinedGroupDeleted(v string) {
	b.emit("joined_deleted", v)
	if b.user != nil {
		b.user.OnJoinedGroupDeleted(v)
	}
}
func (b *groupBridge) OnGroupMemberAdded(v string) {
	b.emit("member_added", v)
	if b.user != nil {
		b.user.OnGroupMemberAdded(v)
	}
}
func (b *groupBridge) OnGroupMemberDeleted(v string) {
	b.emit("member_deleted", v)
	if b.user != nil {
		b.user.OnGroupMemberDeleted(v)
	}
}
func (b *groupBridge) OnGroupApplicationAdded(v string) {
	b.emit("application_added", v)
	if b.user != nil {
		b.user.OnGroupApplicationAdded(v)
	}
}
func (b *groupBridge) OnGroupApplicationDeleted(v string) {
	b.emit("application_deleted", v)
	if b.user != nil {
		b.user.OnGroupApplicationDeleted(v)
	}
}
func (b *groupBridge) OnGroupInfoChanged(v string) {
	b.emit("info_changed", v)
	if b.user != nil {
		b.user.OnGroupInfoChanged(v)
	}
}
func (b *groupBridge) OnGroupDismissed(v string) {
	b.emit("dismissed", v)
	if b.user != nil {
		b.user.OnGroupDismissed(v)
	}
}
func (b *groupBridge) OnGroupMemberInfoChanged(v string) {
	b.emit("member_info_changed", v)
	if b.user != nil {
		b.user.OnGroupMemberInfoChanged(v)
	}
}
func (b *groupBridge) OnGroupApplicationAccepted(v string) {
	b.emit("application_accepted", v)
	if b.user != nil {
		b.user.OnGroupApplicationAccepted(v)
	}
}
func (b *groupBridge) OnGroupApplicationRejected(v string) {
	b.emit("application_rejected", v)
	if b.user != nil {
		b.user.OnGroupApplicationRejected(v)
	}
}

type userBridge struct {
	bus  *event.Bus
	user aim_sdk_callback.OnUserListener
}

func newUserBridge(bus *event.Bus, user aim_sdk_callback.OnUserListener) *userBridge {
	return &userBridge{bus: bus, user: user}
}

func (b *userBridge) emit(t, payload string) {
	emitBridgeEvent(b.bus, event.CategoryIM, "im.user."+t, rawOrString(payload))
}

func (b *userBridge) OnSelfInfoUpdated(v string) {
	b.emit("self_updated", v)
	if b.user != nil {
		b.user.OnSelfInfoUpdated(v)
	}
}
func (b *userBridge) OnUserStatusChanged(v string) {
	b.emit("status_changed", v)
	if b.user != nil {
		b.user.OnUserStatusChanged(v)
	}
}
func (b *userBridge) OnUserCommandAdd(v string) {
	b.emit("command_add", v)
	if b.user != nil {
		b.user.OnUserCommandAdd(v)
	}
}
func (b *userBridge) OnUserCommandDelete(v string) {
	b.emit("command_delete", v)
	if b.user != nil {
		b.user.OnUserCommandDelete(v)
	}
}
func (b *userBridge) OnUserCommandUpdate(v string) {
	b.emit("command_update", v)
	if b.user != nil {
		b.user.OnUserCommandUpdate(v)
	}
}