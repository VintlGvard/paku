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
			SetID("tab_search").
			Nav("", "search_box", "", "tab_updates").
			Color(cSurface, cPrimary).
			Bold(true).
			Height(1),
		tui.Button(" 2 Updates ", "mode_updates").
			SetID("tab_updates").
			Nav("", "search_box", "tab_search", "tab_installed").
			Color(cFg, cSurface1).
			Height(1),
		tui.Button(" 3 Installed ", "mode_installed").
			SetID("tab_installed").
			Nav("", "search_box", "tab_updates", "tab_orphans").
			Color(cFg, cSurface1).
			Height(1),
		tui.Button(" 4 Orphans ", "mode_orphans").
			SetID("tab_orphans").
			Nav("", "search_box", "tab_installed", "btn_help_toggle").
			Color(cFg, cSurface1).
			Height(1),
		tui.Button(" ? Help ", "toggle_help").
			SetID("btn_help_toggle").
			Nav("", "search_box", "tab_orphans", "").
			Color(cMuted, cSurface1).
			Height(1),
	).Height(1).Shrink(0).Gap(1)
}

func buildSearchRow() *tui.Node {
	return tui.Row(
		tui.Text(" 󰍉 ").FG(cCyan),
		tui.Input("search_query", "Search packages (type name or Ctrl+F to focus)...").
			SetID("search_box").
			Grow(1).
			Color(cFg, cSurface).
			Prop("spatial_nav", true).
			NavUp("tab_search").
			NavDown("pkg_table").
			OnSubmit("on_search_submit").
			OnChange("on_search_change"),
	).Height(1).Shrink(0).Gap(1)
}

func buildMainRow() *tui.Node {
	return tui.Row(
		tui.Panel(" Packages (Search) ",
			tui.Table(tableColumns(), nil).
				SetID("pkg_table").
				EmptyText("").
				Grow(1).
				Prop("spatial_nav", true).
				NavUp("search_box").
				NavRight("btn_install").
				OnSelect("on_pkg_select").
				OnChange("on_pkg_change").
				Keymap(map[string]string{
					"1":     "mode_search",
					"2":     "mode_updates",
					"3":     "mode_installed",
					"4":     "mode_orphans",
					"Space": "toggle_mark",
					"i":     "open_confirm_install",
					"r":     "open_confirm_remove",
					"u":     "open_confirm_upgrade",
					"p":     "toggle_pkgbuild",
					"/":     "focus_search",
					"?":     "toggle_help",
				}),
		).SetID("table_panel").Border(true).Grow(3),
		tui.Panel(" Package Details ",
			tui.Column(
				tui.Row(
					tui.Button("Install (F2)", "open_confirm_install").
						SetID("btn_install").
						NavLeft("pkg_table").
						NavDown("btn_info").
						Color(cSurface, cGreen).
						Bold(true).
						Height(1),
					tui.Button("Upgrade (F2)", "open_confirm_upgrade_pkg").
						SetID("btn_upgrade_pkg").
						NavLeft("pkg_table").
						NavDown("btn_info").
						Color(cSurface, cYellow).
						Bold(true).
						Height(1).
						Hidden(true),
					tui.Button("Remove (F3)", "open_confirm_remove").
						SetID("btn_remove").
						NavLeft("pkg_table").
						NavDown("btn_pkgbuild").
						Color(cSurface, cRed).
						Bold(true).
						Height(1).
						Hidden(true),
				).Height(1).Shrink(0).Gap(1),
				tui.Row(
					tui.Button("Info (F5)", "show_info").
						SetID("btn_info").
						Nav("btn_install", "inspector_viewport", "pkg_table", "btn_pkgbuild").
						Color(cCyan, cSurface1).
						Height(1),
					tui.Button("PKGBUILD (F6)", "toggle_pkgbuild").
						SetID("btn_pkgbuild").
						Nav("btn_remove", "inspector_viewport", "btn_info", "btn_web").
						Color(cCyan, cSurface1).
						Height(1),
					tui.Button("Web (F7)", "open_website").
						SetID("btn_web").
						Nav("btn_remove", "inspector_viewport", "btn_pkgbuild", "").
						Color(cFg, cSurface1).
						Height(1),
				).Height(1).Shrink(0).Gap(1),
				tui.Viewport(defaultInspectorText).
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
				span("Enter", cPrimary, true), span(" Inspect · ", cMuted, false),
				span("Space", cYellow, true), span(" Mark · ", cMuted, false),
				span("F2", cGreen, true), span(" Install · ", cMuted, false),
				span("F3", cRed, true), span(" Remove · ", cMuted, false),
				span("F4", cYellow, true), span(" Upgrade · ", cMuted, false),
				span("F6", cCyan, true), span(" PKGBUILD · ", cMuted, false),
				span("Ctrl+F", cPrimary, true), span(" Search · ", cMuted, false),
				span("?", cYellow, true), span(" Help · ", cMuted, false),
				span("Ctrl+Q", cRed, true), span(" Quit", cMuted, false),
			}),
		tui.Text("Ready").SetID("status_msg").FG(cMuted),
	).Height(1).Shrink(0).Justify("space-between")
}

func buildConfirmModal() *tui.Node {
	return tui.Overlay(
		tui.Column(
			tui.Text("Action: Install packages").
				SetID("confirm_action_text").
				FG(cPrimary).
				Bold(true),
			tui.Text("Targets: ...").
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
			tui.Text("Notice: Operation will execute inside PAKU without dropping to CLI.").FG(cMuted),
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
		Height(15).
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
					tui.Button(" Stop (Esc) ", "cancel_exec").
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
				tui.Input("exec_input_text", "Type y/n, password, or number and press Enter...").
					SetID("exec_input").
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
		Key("F10", "cancel_exec")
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
