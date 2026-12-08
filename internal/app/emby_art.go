package app

import "douyin/internal/emby"

// embyCardNameH is the room a poster's name takes, so a grid keeps its rows
// level.
const embyCardNameH = 36

// logoHeld is whether the server holds art for the item's name, which tells a
// page that a title has one of its own.
func (e *embyApp) logoHeld(it emby.Item) bool {
	return e != nil && it.ImageTags["Logo"] != ""
}
