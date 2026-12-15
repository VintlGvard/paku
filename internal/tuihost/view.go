package tuihost

import "github.com/VintlGvard/LugoTUI/tui"

func buildRootView() *tui.Node {
	return tui.Column(
		buildHeaderRow(),
		buildTabRow(),
		buildSearchRow(),
		buildMainRow(),
		buildFooterRow(),
		buildConfirmModal(),
		buildOutputModal(),
		buildHelpModal(),
	).
		SetID("root").
		Grow(1).
		Padding(1).
		Gap(1).
		Color(cFg, cBg).
		Keymap(map[string]string{
			"F1":     "mode_search",
			"Alt+1":  "mode_search",
			"Alt+2":  "mode_updates",
			"Alt+3":  "mode_installed",
			"Alt+4":  "mode_orphans",
			"Ctrl+1": "mode_search",
			"Ctrl+2": "mode_updates",
			"Ctrl+3": "mode_installed",
			"Ctrl+4": "mode_orphans",
			"F2":     "open_confirm_install",
			"F3":     "open_confirm_remove",
			"F4":     "open_confirm_upgrade",
			"F5":     "show_info",
			"F6":     "toggle_pkgbuild",
			"F7":     "open_website",
			"F8":     "open_confirm_clean_cache",
			"F9":     "open_confirm_clean_orphans",
			"Ctrl+F": "focus_search",
			"Ctrl+R": "refresh",
			"Ctrl+D": "clear_marks",
			"Ctrl+U": "open_confirm_upgrade",
			"Ctrl+P": "toggle_pkgbuild",
			"Ctrl+W": "open_website",
			"Escape": "handle_escape",
		})
}

func buildHeaderRow() *tui.Node {
	return tui.Row(
		tui.Row(
			tui.Text("").
				Prop("spans", []any{
					span(" 󰣇 PAKU ", cPrimary, true),
					span("· THE ARCH & AUR TUI ", cCyan, false),
					span(appVersion, cMuted, false),
				}),
			tui.Text("").SetID("marked_badge").Hidden(true),
		).Gap(1),
		tui.Row(
			tui.Spinner("mini_dot").
				SetID("busy_spinner").
				Interval(80).
				FG(cCyan).
				Hidden(true),
			tui.Text("READY").
				SetID("status_badge").
				FG(cGreen).
				Bold(true),
		).Gap(2),
	).Height(1).Shrink(0).Justify("space-between")
}

func buildTabRow() *tui.Node {
	return tui.Row(
		tui.Button(" 1 Search ", "mode_search").
			Filled().
			SetID("tab_search").
			Nav("", "search_box", "", "tab_updates").
			Color(cSurface, cPrimary).
			Bold(true).
			Height(1),
		tui.Button(" 2 Updates ", "mode_updates").
			Filled().
			SetID("tab_updates").
			Nav("", "search_box", "tab_search", "tab_installed").
			Color(cFg, cSurface1).
			Height(1),
		tui.Button(" 3 Installed ", "mode_installed").
			Filled().
			SetID("tab_installed").
			Nav("", "search_box", "tab_updates", "tab_orphans").
			Color(cFg, cSurface1).
			Height(1),
		tui.Button(" 4 Orphans ", "mode_orphans").
			Filled().
			SetID("tab_orphans").
			Nav("", "search_box", "tab_installed", "btn_help_toggle").
			Color(cFg, cSurface1).
			Height(1),
		tui.Button(" ? Help ", "toggle_help").
			Filled().
			SetID("btn_help_toggle").
			Nav("", "search_box", "tab_orphans", "").
			Color(cMuted, cSurface1).
			Height(1),
	).Height(1).Shrink(0).Gap(1)
}

func buildSearchRow() *tui.Node {
	return tui.Row(
		tui.Text(" 󰍉 ").FG(cCyan),
		tui.Input("search_query", "Type to search packages...").
			SetID("search_box").
			Grow(1).
			Color(cFg, cSurface).
			Prop("spatial_nav", true).
			NavUp("tab_search").
			NavDown("pkg_table").
			Key("Ctrl+P", "history").OnSubmit("on_search_submit").
			OnChange("on_search_change"),
		tui.Input("local_filter", "Filter this list…").
			SetID("filter_box").Hidden(true).Grow(1).Color(cFg, cSurface).
			Key("Ctrl+F", "focus_search").
			OnChange("filter_change").OnSubmit("filter_done").NavDown("pkg_table"),
		tui.Text("/ Filter · f Scope").SetID("filter_hint").FG(cCyan).Shrink(0),
	).Height(1).Shrink(0).Gap(1)
}

func buildMainRow() *tui.Node {
	return tui.Row(
		tui.Panel(" Packages (Search) ",
			packageTable("pkg_table"), packageTable("updates_table"), packageTable("installed_table"), packageTable("orphans_table"),
		).SetID("table_panel").Border(true).Grow(3),
		tui.Panel(" Package Details ",
			tui.Column(
				tui.Row(
					tui.Button("F2 Install", "open_confirm_install").Filled().
						SetID("btn_install").
						NavLeft("pkg_table").
						NavDown("btn_info").
						Color(cSurface, cGreen).
						Bold(true).
						Height(1),
					tui.Button("F2 Upgrade", "open_confirm_install").Filled().
						SetID("btn_upgrade_pkg").
						NavLeft("pkg_table").
						NavDown("btn_info").
						Color(cSurface, cYellow).
						Bold(true).
						Height(1).
						Hidden(true),
					tui.Button("F3 Remove", "open_confirm_remove").Filled().
						SetID("btn_remove").
						NavLeft("pkg_table").
						NavDown("btn_pkgbuild").
						Color(cSurface, cRed).
						Bold(true).
						Height(1).
						Hidden(true),
				).Height(1).Shrink(0).Gap(1),
				tui.Row(
					tui.Button("F5 Info", "show_info").Plain().
						SetID("btn_info").
						Nav("btn_install", "inspector_viewport", "pkg_table", "btn_pkgbuild").
						Color(cCyan, cSurface1).
						Height(1),
					tui.Button("F6 PKGBUILD", "toggle_pkgbuild").Plain().
						SetID("btn_pkgbuild").
						Nav("btn_remove", "inspector_viewport", "btn_info", "btn_web").
						Color(cCyan, cSurface1).
						Height(1),
					tui.Button("F7 Web", "open_website").Plain().
						SetID("btn_web").
						Nav("btn_remove", "inspector_viewport", "btn_pkgbuild", "").
						Color(cFg, cSurface1).
						Height(1),
				).Height(1).Shrink(0).Gap(1),
				tui.Text("").SetID("dependency_hint").Hidden(true).Height(1).FG(cCyan),
				tui.Input("recipe_find", "Find in PKGBUILD…").SetID("find_box").Hidden(true).Height(1).OnSubmit("find_submit"),
				tui.Viewport(defaultInspectorText).
					Keymap(map[string]string{"[": "dep_prev", "]": "dep_next", "d": "dep_open", "Backspace": "dep_back", "v": "raw_info", "/": "find_recipe", "n": "next_hit", "Alt+n": "prev_hit", "Alt+c": "copy_details", "Alt+w": "copy_url"}).
					SetID("inspector_viewport").
					Grow(1).
					ShowLineNumbers(false).
					SoftWrap(true).
					BG(cSurface).
					Prop("spatial_nav", true).
					NavUp("btn_info").
					NavLeft("pkg_table"),
			).Grow(1).Gap(1),
		).SetID("inspector_panel").Border(true).Grow(2),
	).Grow(1).Gap(1)
}

func buildFooterRow() *tui.Node {
	return tui.Row(
		tui.Text("").
			SetID("help_bar").
			Prop("spans", []any{
				span("Ctrl+F", cPrimary, true), span(" Search  ", cFg, false),
				span("Space", cYellow, true), span(" Mark  ", cFg, false),
				span("F4", cYellow, true), span(" System upgrade  ", cFg, false),
				span("Ctrl+Q", cRed, true), span(" Quit", cFg, false),
			}).Shrink(0),
		tui.Text("Ready").SetID("status_msg").FG(cCyan),
	).Height(1).Shrink(0).Gap(2).Justify("space-between")
}

func buildConfirmModal() *tui.Node {
	return tui.Overlay(
		tui.Column(
			tui.Text("Action: Install packages").
				SetID("confirm_action_text").
				FG(cPrimary).
				Bold(true),
			tui.Viewport("").Grow(1).SoftWrap(true).
				SetID("confirm_targets_text").
				FG(cFg),
			tui.Text(" 󰌆 Checking sudo status... ").
				SetID("confirm_sudo_badge").
				FG(cMuted),
			tui.Row(
				tui.Text("Password: ").FG(cYellow).Bold(true),
				tui.Input("sudo_password", "Leave empty if sudo active...").
					SetID("sudo_password_input").
					Echo("password").
					Prop("echo_character", "*").
					Grow(1).
					Color(cFg, cSurface1).
					NavRight("btn_toggle_password").
					NavDown("btn_modal_confirm").
					OnSubmit("execute_confirmed_action").
					Keymap(map[string]string{
						"Ctrl+S": "toggle_password_visibility",
						"Ctrl+P": "toggle_password_visibility",
					}),
				tui.Button(" Show ", "toggle_password_visibility").
					SetID("btn_toggle_password").
					NavLeft("sudo_password_input").
					NavDown("btn_modal_confirm").
					Color(cCyan, cSurface2).
					Height(1),
			).Height(1).Gap(1),
			tui.Text("Review the full transaction in the console before accepting.").FG(cMuted),
			tui.Row(
				tui.Button(" Cancel (Esc) ", "close_confirm_modal").
					SetID("btn_modal_cancel").
					Nav("sudo_password_input", "", "", "btn_modal_confirm").
					Color(cFg, cSurface2).
					Height(1),
				tui.Button(" Execute (Enter) ", "execute_confirmed_action").
					SetID("btn_modal_confirm").
					Nav("sudo_password_input", "", "btn_modal_cancel", "").
					Color(cSurface, cGreen).
					Bold(true).
					Height(1),
			).Height(1).Gap(2).Justify("end"),
		).Grow(1).Gap(1),
	).
		SetID("confirm_modal").
		Hidden(true).
		Modal(true).
		Prop("position", "absolute").
		Prop("left", "15%").
		Prop("top", "20%").
		Prop("width", "70%").
		Height(18).
		ZIndex(20).
		Border(true).
		Padding(1).
		Title(" 󰣇 Confirm Operation ").
		BG(cSurface)
}

func buildOutputModal() *tui.Node {
	return tui.Overlay(
		tui.Column(
			tui.Row(
				tui.Row(
					tui.Spinner("mini_dot").
						SetID("exec_spinner").
						Interval(80).
						FG(cCyan),
					tui.Text("Executing command...").
						SetID("exec_status_text").
						FG(cCyan).
						Bold(true),
				).Gap(1),
				tui.Row(
					tui.Button(" Stop (Esc ×2) ", "cancel_exec").
						SetID("btn_output_cancel").
						Color(cSurface, cRed).
						Height(1),
					tui.Button(" Close ", "close_output_modal").
						SetID("btn_output_close").
						Color(cSurface, cPrimary).
						Bold(true).
						Height(1),
				).Gap(1),
			).Height(1).Shrink(0).Justify("space-between"),
			tui.Progress(0.0).
				SetID("exec_progress").
				Prop("animated", true).
				Gradient(cCyan, cGreen).
				Prop("percent_format", " %3.0f%%").
				Height(1).
				Shrink(0),
			tui.Viewport("Starting package manager...\n").
				SetID("exec_output_viewport").
				Grow(1).
				ShowLineNumbers(false).
				SoftWrap(true).
				Color(cFg, cBg),
			tui.Row(
				tui.Text(" Respond: ").
					SetID("prompt_label").
					FG(cYellow).
					Bold(true),
				tui.Input("exec_input_text", "Masked input · Enter to send").
					SetID("exec_input").Echo("password").
					OnSubmit("submit_exec_input").
					Grow(1).
					Height(1).
					Color(cFg, cSurface1),
				tui.Button(" Y (Yes) ", "send_prompt_yes").
					SetID("btn_prompt_yes").
					Color(cSurface, cGreen).
					Bold(true).
					Height(1),
				tui.Button(" N (No) ", "send_prompt_no").
					SetID("btn_prompt_no").
					Color(cSurface, cRed).
					Bold(true).
					Height(1),
				tui.Button(" Enter (Default) ", "send_prompt_enter").
					SetID("btn_prompt_enter").
					Color(cFg, cSurface2).
					Height(1),
				tui.Button(" Send ", "submit_exec_input").
					SetID("btn_prompt_send").
					Color(cSurface, cPrimary).
					Bold(true).
					Height(1),
			).SetID("exec_prompt_bar").Height(1).Shrink(0).Gap(1),
		).Grow(1).Gap(1),
	).
		SetID("output_modal").
		Hidden(true).
		Modal(true).
		Prop("position", "absolute").
		Prop("left", "5%").
		Prop("top", "5%").
		Prop("width", "90%").
		Prop("height", "90%").
		ZIndex(30).
		Border(true).
		Padding(1).
		Title(" 󰣇 Package Manager Console ").
		BG(cSurface).
		Key("F10", "cancel_exec").Key("F12", "force_exec")
}

func buildHelpModal() *tui.Node {
	return tui.Overlay(
		tui.Column(
			tui.Viewport(helpCheatsheetText).
				SetID("help_viewport").
				Grow(1).
				ShowLineNumbers(false).
				SoftWrap(true).
				BG(cBg).
				NavDown("btn_help_close"),
			tui.Row(
				tui.Button(" Close (Esc) ", "toggle_help").
					SetID("btn_help_close").
					NavUp("help_viewport").
					Color(cSurface, cPrimary).
					Bold(true).
					Height(1),
			).Height(1).Justify("end"),
		).Grow(1).Gap(1),
	).
		SetID("help_modal").
		Hidden(true).
		Modal(true).
		Prop("position", "absolute").
		Prop("left", "15%").
		Prop("top", "15%").
		Prop("width", "70%").
		Prop("height", "70%").
		ZIndex(40).
		Border(true).
		Padding(1).
		Title(" 󰣇 PAKU Cheatsheet & Keymap ").
		BG(cSurface)
}

func packageTable(id string) *tui.Node {
	return tui.Table(tableColumns(), nil).
		SetID(id).Hidden(id != "pkg_table").
		EmptyText("").
		Grow(1).
		Prop("spatial_nav", true).
		NavUp("search_box").
		NavRight("btn_install").
		OnSelect("on_pkg_select").
		OnChange("on_pkg_change").
		Keymap(map[string]string{
			"1":      "mode_search",
			"[":      "catalog_prev",
			"]":      "catalog_next",
			"2":      "mode_updates",
			"3":      "mode_installed",
			"4":      "mode_orphans",
			"Space":  "toggle_mark",
			"i":      "open_confirm_install",
			"r":      "open_confirm_remove",
			"u":      "open_confirm_upgrade",
			"p":      "toggle_pkgbuild",
			"/":      "filter",
			"c":      "fresh_updates",
			"f":      "scope",
			"l":      "show_files",
			"e":      "keep",
			"Ctrl+X": "remove_deps",
			"y":      "copy_name",
			"Alt+y":  "copy_install",
			"Alt+w":  "copy_url",
			"Alt+c":  "copy_details",
			"?":      "toggle_help",
		})
}
