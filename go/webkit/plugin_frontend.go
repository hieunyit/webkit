package webkit

// PluginFrontendSlots records the frontend slots that plugin id contributes (keys of `slots` in its
// frontend/index.ts, plus context.switcher and search.result for `contextSwitcher` / `search`). `webkit-plugin sync`
// extracts them and emits the call in cmd/server/plugins_gen.go, next to UsePlugin. At Build every slot must be
// listed in the manifest's capabilities.slots; otherwise the plugin is failed with a `slot` capability violation
// (PLATFORM-EXT-PLAN §1.9.1), like a route or permission outside its capabilities. Calling it again replaces the
// list; an id that is not a registered plugin is ignored.
func (a *App) PluginFrontendSlots(id string, slots ...string) *App {
	if a.pluginSlots == nil {
		a.pluginSlots = map[string][]string{}
	}
	a.pluginSlots[id] = append([]string{}, slots...)
	return a
}
