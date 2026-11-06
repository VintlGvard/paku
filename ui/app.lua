local ui = require('ui')

local c_bg = "#1e1e2e"
local c_surface = "#181825"
local c_surface1 = "#313244"
local c_surface2 = "#45475a"
local c_fg = "#cdd6f4"
local c_muted = "#6c7086"
local c_primary = "#89b4fa"
local c_cyan = "#89dceb"
local c_green = "#a6e3a1"
local c_yellow = "#f9e2af"
local c_red = "#f38ba8"

local marked = {}

local function ev_get(ev, key, default)
  if not ev then return default end
  if ev[key] ~= nil then return ev[key] end
  if ev.payload and ev.payload[key] ~= nil then return ev.payload[key] end
  return default
end

local function update_action_buttons(status)
  status = status or "-"
  if status == "installed" then
    ui.patch("btn_install", { hidden = true })
    ui.patch("btn_upgrade_pkg", { hidden = true })
    ui.patch("btn_remove", { hidden = false })
    ui.patch("pkg_table", { nav_right = "btn_remove" })
  elseif status == "pending" or status == "update" then
    ui.patch("btn_install", { hidden = true })
    ui.patch("btn_upgrade_pkg", { hidden = false })
    ui.patch("btn_remove", { hidden = false })
    ui.patch("pkg_table", { nav_right = "btn_upgrade_pkg" })
  elseif status == "unneeded" or status == "orphan" then
    ui.patch("btn_install", { hidden = true })
    ui.patch("btn_upgrade_pkg", { hidden = true })
    ui.patch("btn_remove", { hidden = false })
    ui.patch("pkg_table", { nav_right = "btn_remove" })
  else
    ui.patch("btn_install", { hidden = false })
    ui.patch("btn_upgrade_pkg", { hidden = true })
    ui.patch("btn_remove", { hidden = true })
    ui.patch("pkg_table", { nav_right = "btn_install" })
  end
end

local function set_status(msg, badge, badge_color)
  ui.patch("status_msg", { text = msg or "Ready" })
  if badge then
    ui.patch("status_badge", { text = badge, fg = badge_color or c_green })
  end
end

local function set_busy(busy)
  ui.patch("busy_spinner", { hidden = not busy })
end

local function inspect_pkg(row, delay_ms)
  if type(row) ~= "table" or not row[2] or row[2] == "" then return end
  local pkg_name = row[2]
  local status = row[4] or "-"
  ui.set("selected_pkg", pkg_name)
  ui.set("selected_status", status)
  update_action_buttons(status)
  ui.set("inspect_mode", "info")
  ui.patch("inspector_panel", { title = " " .. pkg_name .. " (Info) " })
  ui.patch("inspector_viewport", { text = "Loading details for " .. pkg_name .. "...", show_line_numbers = false })
  set_busy(true)
  set_status("Inspecting: " .. pkg_name, "INSPECT", c_cyan)
  if delay_ms and delay_ms > 0 then
    host.dispatch("fetch_info", { name = pkg_name, delay_ms = delay_ms })
  else
    host.dispatch("fetch_info", { name = pkg_name })
  end
end

local function select_first_pkg(rows)
  local cur_pkg = ui.get("selected_pkg")
  local target_row = nil
  if cur_pkg and cur_pkg ~= "" and rows then
    for _, r in ipairs(rows) do
      if r[2] == cur_pkg then
        target_row = r
        break
      end
    end
  end
  if not target_row and rows and rows[1] then
    target_row = rows[1]
  end

  if target_row and target_row[2] and target_row[2] ~= "" then
    if not cur_pkg or cur_pkg == "" or cur_pkg ~= target_row[2] then
      inspect_pkg(target_row, 0)
    else
      update_action_buttons(target_row[4] or "-")
    end
  else
    update_action_buttons("-")
  end
end

local function update_marked_status()
  local count = 0
  for _ in pairs(marked) do count = count + 1 end
  if count > 0 then
    ui.patch("marked_badge", { text = " " .. tostring(count) .. " marked ", hidden = false, bg = c_yellow, fg = c_surface, bold = true })
  else
    ui.patch("marked_badge", { text = "", hidden = true })
  end
end

local function update_tab_styles(active_tab)
  local tabs = { "search", "updates", "installed", "orphans" }
  for _, t in ipairs(tabs) do
    if t == active_tab then
      ui.patch("tab_" .. t, { bg = c_primary, fg = c_surface, bold = true })
    else
      ui.patch("tab_" .. t, { bg = c_surface1, fg = c_fg, bold = false })
    end
  end
end

local function get_targets()
  local targets = {}
  for p in pairs(marked) do table.insert(targets, p) end
  if #targets == 0 then
    local cur = ui.get("selected_pkg")
    if cur and cur ~= "" then table.insert(targets, cur) end
  end
  return targets
end

local function open_confirm(action_label, base_cmd)
  local targets = get_targets()
  if #targets == 0 then
    set_status("Select or mark packages first", "WARN", c_yellow)
    return
  end
  local cmd = {}
  for _, c in ipairs(base_cmd) do table.insert(cmd, c) end
  for _, t in ipairs(targets) do table.insert(cmd, t) end
  ui.set("pending_action_cmd", cmd)
  ui.set("confirm_modal_hidden", false)
  ui.set("show_password", false)
  ui.patch("confirm_action_text", { text = "Action: " .. action_label .. " " .. tostring(#targets) .. " package(s)" })
  ui.patch("confirm_targets_text", { text = "Packages: " .. table.concat(targets, ", ") })
  ui.patch("confirm_sudo_badge", { text = " 󰌆 Checking sudo status... ", fg = c_muted, bold = false })
  ui.patch("sudo_password_input", { echo = "password", echo_character = "*", text = "" })
  ui.patch("btn_toggle_password", { text = " Show ", fg = c_cyan })
  ui.set("sudo_password", "")
  ui.patch("confirm_modal", { hidden = false })
  ui.focus("sudo_password_input")
  host.dispatch("check_sudo", {})
end

local function do_close_output_modal()
  ui.set("output_modal_hidden", true)
  ui.set("exec_running", false)
  ui.patch("output_modal", { hidden = true })
  ui.focus("pkg_table")
end

local exec_tracker = {
  active = false,
  download_active = false,
  total_download_mb = 0,
  progress = 0.0,
}

local function reset_exec_tracker()
  exec_tracker.active = true
  exec_tracker.download_active = false
  exec_tracker.total_download_mb = 0
  exec_tracker.progress = 0.0
  ui.patch("exec_progress", { percent = 0.0 })
end

local function parse_size_mb(val_str, unit_str)
  local val = tonumber(val_str)
  if not val then return nil end
  local u = string.lower(unit_str or "")
  if string.find(u, "g") then
    return val * 1024.0
  elseif string.find(u, "m") then
    return val
  elseif string.find(u, "k") then
    return val / 1024.0
  elseif string.find(u, "b") then
    return val / (1024.0 * 1024.0)
  end
  return val
end

local function parse_chunk_progress(raw_chunk)
  if not exec_tracker.active or not raw_chunk or raw_chunk == "" then return end

  local chunk = raw_chunk
  if string.find(chunk, "\27") then
    chunk = string.gsub(chunk, "\27%[[%d;?]*[a-zA-Z]", "")
    chunk = string.gsub(chunk, "\27%(%a", "")
    chunk = string.gsub(chunk, "\27%]0;[^\7]*\7", "")
  end

  local t_val, t_unit = string.match(chunk, "Total%s+Download%s+Size:%s*([%d%.]+)%s*(%a+)")
  if not t_val then
    t_val, t_unit = string.match(chunk, "Download%s+Size:%s*([%d%.]+)%s*(%a+)")
  end
  if t_val then
    local mb = parse_size_mb(t_val, t_unit)
    if mb and mb > 0 then
      exec_tracker.total_download_mb = mb
      exec_tracker.download_active = true
    end
    return
  end

  local lower = string.lower(chunk)
  if string.find(chunk, "%-> Downloading") or string.find(chunk, ":: Retrieving packages") then
    exec_tracker.download_active = true
    exec_tracker.progress = 0.0
    ui.patch("exec_progress", { percent = 0.0 })
    local dl_file = string.match(chunk, "Downloading%s+([^%.%s\n\r]+%.?[^%s\n\r]*)")
    if dl_file then
      ui.patch("exec_status_text", { text = "Downloading " .. dl_file .. "...", fg = c_cyan })
    else
      ui.patch("exec_status_text", { text = "Downloading sources...", fg = c_cyan })
    end
  elseif string.find(chunk, "==> Retrieving sources") or
     string.find(chunk, "Receiving objects") or
     string.find(chunk, "%% Total") or
     string.find(chunk, "%% Received") or
     string.find(chunk, "Resuming transfer") or
     string.find(lower, "downloading") then
    exec_tracker.download_active = true
  end

  if string.find(chunk, "==> Starting build") then
    exec_tracker.download_active = false
    ui.patch("exec_status_text", { text = "Building package...", fg = c_yellow })
  elseif string.find(chunk, "==> Entering fakeroot") or string.find(chunk, "==> Starting package") then
    exec_tracker.download_active = false
    ui.patch("exec_status_text", { text = "Packaging...", fg = c_yellow })
  elseif string.find(chunk, ":: Processing package changes") or string.find(chunk, "==> Installing") then
    exec_tracker.download_active = false
    ui.patch("exec_status_text", { text = "Installing package...", fg = c_cyan })
  elseif string.find(chunk, ":: Running post%-transaction hooks") then
    exec_tracker.download_active = false
    ui.patch("exec_status_text", { text = "Running post-transaction hooks...", fg = c_cyan })
  elseif string.find(chunk, "==> Validating source files") or
         string.find(chunk, "==> Extracting sources") or
         string.find(chunk, "==> Checking runtime dependencies") or
         string.find(chunk, "%(%s*%d+/%d+%s*%)") then
    exec_tracker.download_active = false
  end

  local new_p = exec_tracker.progress

  for line in string.gmatch(chunk, "[^\r\n]+") do
    local p1, s1 = string.match(line, "^%s*(%d+)%s+([%d%.]+[kKmMgGtT]?)")
    if p1 and s1 ~= "0" and s1 ~= "" then
      exec_tracker.download_active = true
      local pct = tonumber(p1)
      local has_unit = string.find(string.lower(s1), "[kmgt]")
      local is_tiny = (not has_unit) and ((tonumber(s1) or 0) < 10000)
      if pct and pct >= 0 and pct <= 100 and not is_tiny then
        local p_norm = pct / 100.0
        if p_norm > new_p or (p_norm <= 0.2 and new_p >= 0.8) then
          new_p = p_norm
        end
      end
    end

    if exec_tracker.download_active then
      if string.find(line, "/") then
        for c_v, c_u, t_v, t_u in string.gmatch(line, "([%d%.]+)%s*([A-Za-z]+)%s*/%s*([%d%.]+)%s*([A-Za-z]+)") do
          local cur = parse_size_mb(c_v, c_u)
          local tot = parse_size_mb(t_v, t_u)
          if cur and tot and tot > 0 then
            local pct = math.floor((cur / tot) * 100 + 0.5) / 100.0
            if (pct > new_p or (pct <= 0.2 and new_p >= 0.8)) and pct <= 1.0 then
              new_p = pct
            end
          end
        end
      elseif exec_tracker.total_download_mb > 0 then
        for c_v, c_u in string.gmatch(line, "([%d%.]+)%s*([KkMmGg]i?B)") do
          local cur = parse_size_mb(c_v, c_u)
          if cur and cur > 0 and cur <= exec_tracker.total_download_mb then
            local pct = math.floor((cur / exec_tracker.total_download_mb) * 100 + 0.5) / 100.0
            if (pct > new_p or (pct <= 0.2 and new_p >= 0.8)) and pct <= 1.0 then
              new_p = pct
            end
          end
        end
      end

      if string.find(line, "%%") then
        for p in string.gmatch(line, "%(%s*(%d+)%%%s*%)") do
          local pct = tonumber(p)
          if pct and pct >= 0 and pct <= 100 then
            local p_norm = pct / 100.0
            if p_norm > new_p or (p_norm <= 0.2 and new_p >= 0.8) then new_p = p_norm end
          end
        end

        for p in string.gmatch(line, "Receiving objects:%s*(%d+)%%") do
          local pct = tonumber(p)
          if pct and pct >= 0 and pct <= 100 then
            local p_norm = pct / 100.0
            if p_norm > new_p or (p_norm <= 0.2 and new_p >= 0.8) then new_p = p_norm end
          end
        end

        for p in string.gmatch(line, "%s+(%d+)%%%s+") do
          local pct = tonumber(p)
          if pct and pct >= 0 and pct <= 100 then
            local p_norm = pct / 100.0
            if p_norm > new_p or (p_norm <= 0.2 and new_p >= 0.8) then new_p = p_norm end
          end
        end
      end
    end
  end

  if new_p ~= exec_tracker.progress then
    if new_p > exec_tracker.progress or (new_p <= 0.2 and exec_tracker.progress >= 0.8) then
      exec_tracker.progress = new_p
      ui.patch("exec_progress", { percent = new_p })
      ui.patch("exec_status_text", { text = string.format("Downloading: %.0f%%", new_p * 100), fg = c_cyan })
    end
  end
end

local function clean_terminal_chunk(chunk)
  if not string.find(chunk, "[\27\r]") then
    return chunk
  end
  local s = string.gsub(chunk, "\27%[[%d;?]*[a-zA-Z]", "")
  s = string.gsub(s, "\27%(%a", "")
  s = string.gsub(s, "\27%]0;[^\7]*\7", "")
  s = string.gsub(s, "\r\n?", "\n")
  return s
end

return {
  api_version = 1,
  spatial_nav = true,

  view = function()
    return ui.column {
      grow = 1,
      padding = 1,
      gap = 1,
      bg = c_bg,
      fg = c_fg,

      ui.row {
        height = 1,
        shrink = 0,
        justify = "space-between",
        ui.row {
          gap = 1,
          ui.text {
            spans = {
              { text = " 󰣇 PAKU ", fg = c_primary, bold = true },
              { text = "· THE ARCH & AUR TUI ", fg = c_cyan },
              { text = "v0.3.0", fg = c_muted },
            },
          },
          ui.text { id = "marked_badge", text = "", hidden = true },
        },
        ui.row {
          gap = 2,
          ui.spinner { id = "busy_spinner", preset = "mini_dot", interval = 80, fg = c_cyan, hidden = true },
          ui.text { id = "status_badge", text = "READY", fg = c_green, bold = true },
        },
      },

      ui.row {
        height = 1,
        shrink = 0,
        gap = 1,
        ui.button { id = "tab_search", text = " 1 Search ", on_click = "mode_search", nav_right = "tab_updates", nav_down = "search_box", bg = c_primary, fg = c_surface, bold = true, height = 1 },
        ui.button { id = "tab_updates", text = " 2 Updates ", on_click = "mode_updates", nav_left = "tab_search", nav_right = "tab_installed", nav_down = "search_box", bg = c_surface1, fg = c_fg, height = 1 },
        ui.button { id = "tab_installed", text = " 3 Installed ", on_click = "mode_installed", nav_left = "tab_updates", nav_right = "tab_orphans", nav_down = "search_box", bg = c_surface1, fg = c_fg, height = 1 },
        ui.button { id = "tab_orphans", text = " 4 Orphans ", on_click = "mode_orphans", nav_left = "tab_installed", nav_right = "btn_help_toggle", nav_down = "search_box", bg = c_surface1, fg = c_fg, height = 1 },
        ui.button { id = "btn_help_toggle", text = " ? Help ", on_click = "toggle_help", nav_left = "tab_orphans", nav_down = "search_box", bg = c_surface1, fg = c_muted, height = 1 },
      },

      ui.row {
        height = 1,
        shrink = 0,
        gap = 1,
        ui.text { text = " 󰍉 ", fg = c_cyan },
        ui.input {
          id = "search_box",
          bind = "search_query",
          placeholder = "Search packages (type name or Ctrl+F to focus)...",
          grow = 1,
          bg = c_surface,
          fg = c_fg,
          nav_up = "tab_search",
          nav_down = "pkg_table",
          on_submit = "on_search_submit",
          on_change = "on_search_change",
        },
      },

      ui.row {
        grow = 1,
        gap = 1,

        ui.panel {
          id = "table_panel",
          title = " Packages (Search) ",
          border = true,
          grow = 3,
          ui.table {
            id = "pkg_table",
            grow = 1,
            columns = {
              { title = "Repo", width = 10 },
              { title = "Package Name", width = 24 },
              { title = "Version", width = 18 },
              { title = "Status", width = 12 },
              { title = "Votes/Pop", width = 12, align = "right" },
            },
            rows = {},
            nav_up = "search_box",
            nav_right = "btn_install",
            on_select = "on_pkg_select",
            on_change = "on_pkg_change",
            keymap = {
              ["1"] = "mode_search",
              ["2"] = "mode_updates",
              ["3"] = "mode_installed",
              ["4"] = "mode_orphans",
              ["Space"] = "toggle_mark",
              ["i"] = "open_confirm_install",
              ["r"] = "open_confirm_remove",
              ["u"] = "open_confirm_upgrade",
              ["p"] = "toggle_pkgbuild",
              ["/"] = "focus_search",
              ["?"] = "toggle_help",
            },
          },
        },

        ui.panel {
          id = "inspector_panel",
          title = " Package Details ",
          border = true,
          grow = 2,
          ui.column {
            grow = 1,
            gap = 1,

            ui.row {
              height = 1,
              shrink = 0,
              gap = 1,
              ui.button { id = "btn_install", text = "Install (F2)", on_click = "open_confirm_install", nav_left = "pkg_table", nav_down = "btn_info", bg = c_green, fg = c_surface, bold = true, height = 1 },
              ui.button { id = "btn_upgrade_pkg", text = "Upgrade (F2)", on_click = "open_confirm_upgrade_pkg", nav_left = "pkg_table", nav_down = "btn_info", bg = c_yellow, fg = c_surface, bold = true, height = 1, hidden = true },
              ui.button { id = "btn_remove", text = "Remove (F3)", on_click = "open_confirm_remove", nav_left = "pkg_table", nav_down = "btn_pkgbuild", bg = c_red, fg = c_surface, bold = true, height = 1, hidden = true },
            },
            ui.row {
              height = 1,
              shrink = 0,
              gap = 1,
              ui.button { id = "btn_info", text = "Info (F5)", on_click = "show_info", nav_up = "btn_install", nav_left = "pkg_table", nav_down = "inspector_viewport", bg = c_surface1, fg = c_cyan, height = 1 },
              ui.button { id = "btn_pkgbuild", text = "PKGBUILD (F6)", on_click = "toggle_pkgbuild", nav_up = "btn_remove", nav_left = "btn_info", nav_down = "inspector_viewport", bg = c_surface1, fg = c_cyan, height = 1 },
              ui.button { id = "btn_web", text = "Web (F7)", on_click = "open_website", nav_up = "btn_remove", nav_left = "btn_pkgbuild", nav_down = "inspector_viewport", bg = c_surface1, fg = c_fg, height = 1 },
            },

            ui.viewport {
              id = "inspector_viewport",
              grow = 1,
              text = "Select a package in table to inspect info or PKGBUILD.\n\nShortcuts:\n  Space:   Mark package for batch operations\n  i / F2:  Install selected / marked\n  r / F3:  Remove selected / marked\n  u / F4:  Full system upgrade\n  Arrows:  Full 2D navigation",
              show_line_numbers = false,
              soft_wrap = true,
              bg = c_surface,
              nav_up = "btn_info",
              nav_left = "pkg_table",
            },
          },
        },
      },

      ui.row {
        height = 1,
        shrink = 0,
        justify = "space-between",
        ui.text {
          id = "help_bar",
          spans = {
            { text = "Enter", fg = c_primary, bold = true }, { text = " Inspect · ", fg = c_muted },
            { text = "Space", fg = c_yellow, bold = true }, { text = " Mark · ", fg = c_muted },
            { text = "F2", fg = c_green, bold = true }, { text = " Install · ", fg = c_muted },
            { text = "F3", fg = c_red, bold = true }, { text = " Remove · ", fg = c_muted },
            { text = "F4", fg = c_yellow, bold = true }, { text = " Upgrade · ", fg = c_muted },
            { text = "F6", fg = c_cyan, bold = true }, { text = " PKGBUILD · ", fg = c_muted },
            { text = "Ctrl+F", fg = c_primary, bold = true }, { text = " Search · ", fg = c_muted },
            { text = "?", fg = c_yellow, bold = true }, { text = " Help · ", fg = c_muted },
            { text = "Ctrl+Q", fg = c_red, bold = true }, { text = " Quit", fg = c_muted },
          },
        },
        ui.text { id = "status_msg", text = "Ready", fg = c_muted },
      },

      ui.overlay {
        id = "confirm_modal",
        hidden = true,
        modal = true,
        position = "absolute",
        left = "15%",
        top = "20%",
        width = "70%",
        height = 15,
        z_index = 20,
        border = true,
        padding = 1,
        title = " 󰣇 Confirm Operation ",
        bg = c_surface,
        ui.column {
          grow = 1,
          gap = 1,
          ui.text { id = "confirm_action_text", text = "Action: Install packages", fg = c_primary, bold = true },
          ui.text { id = "confirm_targets_text", text = "Targets: ...", fg = c_fg },
          ui.text { id = "confirm_sudo_badge", text = " 󰌆 Checking sudo status... ", fg = c_muted },
          ui.row {
            height = 1,
            gap = 1,
            ui.text { text = "Password: ", fg = c_yellow, bold = true },
            ui.input {
              id = "sudo_password_input",
              bind = "sudo_password",
              echo = "password",
              echo_character = "*",
              placeholder = "Leave empty if sudo active...",
              grow = 1,
              bg = c_surface1,
              fg = c_fg,
              nav_right = "btn_toggle_password",
              nav_down = "btn_modal_confirm",
              on_submit = "execute_confirmed_action",
              keymap = {
                ["Ctrl+S"] = "toggle_password_visibility",
                ["Ctrl+P"] = "toggle_password_visibility",
              },
            },
            ui.button {
              id = "btn_toggle_password",
              text = " Show ",
              on_click = "toggle_password_visibility",
              nav_left = "sudo_password_input",
              nav_down = "btn_modal_confirm",
              bg = c_surface2,
              fg = c_cyan,
              height = 1,
            },
          },
          ui.text { text = "Notice: Operation will execute inside PAKU without dropping to CLI.", fg = c_muted },
          ui.row {
            height = 1,
            gap = 2,
            justify = "end",
            ui.button { id = "btn_modal_cancel", text = " Cancel (Esc) ", on_click = "close_confirm_modal", nav_up = "sudo_password_input", bg = c_surface2, fg = c_fg, height = 1 },
            ui.button { id = "btn_modal_confirm", text = " Execute (Enter) ", on_click = "execute_confirmed_action", nav_up = "sudo_password_input", bg = c_green, fg = c_surface, bold = true, height = 1 },
          },
        },
      },

      ui.overlay {
        id = "output_modal",
        hidden = true,
        modal = true,
        position = "absolute",
        left = "5%",
        top = "5%",
        width = "90%",
        height = "90%",
        z_index = 30,
        border = true,
        padding = 1,
        title = " 󰣇 Package Manager Console ",
        bg = c_surface,
        ui.column {
          grow = 1,
          gap = 1,
          ui.row {
            height = 1,
            shrink = 0,
            justify = "space-between",
            ui.row {
              gap = 1,
              ui.spinner { id = "exec_spinner", preset = "mini_dot", interval = 80, fg = c_cyan },
              ui.text { id = "exec_status_text", text = "Executing command...", fg = c_cyan, bold = true },
            },
            ui.row {
              gap = 1,
              ui.button { id = "btn_output_cancel", text = " Stop (Esc) ", on_click = "cancel_exec", bg = c_red, fg = c_surface, height = 1 },
              ui.button { id = "btn_output_close", text = " Close ", on_click = "close_output_modal", bg = c_primary, fg = c_surface, bold = true, height = 1 },
            },
          },
          ui.progress {
            id = "exec_progress",
            percent = 0.0,
            animated = true,
            gradient = { c_cyan, c_green },
            percent_format = " %3.0f%%",
            height = 1,
            shrink = 0,
          },
          ui.viewport {
            id = "exec_output_viewport",
            grow = 1,
            show_line_numbers = false,
            soft_wrap = true,
            bg = c_bg,
            fg = c_fg,
            text = "Starting package manager...\n",
          },
          ui.row {
            id = "exec_prompt_bar",
            height = 1,
            shrink = 0,
            gap = 1,
            ui.text { id = "prompt_label", text = " Respond: ", fg = c_yellow, bold = true },
            ui.input {
              id = "exec_input",
              bind = "exec_input_text",
              placeholder = "Type y/n, password, or number and press Enter...",
              on_submit = "submit_exec_input",
              grow = 1,
              height = 1,
              bg = c_surface1,
              fg = c_fg,
            },
            ui.button { id = "btn_prompt_yes", text = " Y (Yes) ", on_click = "send_prompt_yes", bg = c_green, fg = c_surface, bold = true, height = 1 },
            ui.button { id = "btn_prompt_no", text = " N (No) ", on_click = "send_prompt_no", bg = c_red, fg = c_surface, bold = true, height = 1 },
            ui.button { id = "btn_prompt_enter", text = " Enter (Default) ", on_click = "send_prompt_enter", bg = c_surface2, fg = c_fg, height = 1 },
            ui.button { id = "btn_prompt_send", text = " Send ", on_click = "submit_exec_input", bg = c_primary, fg = c_surface, bold = true, height = 1 },
          },
        },
      },

      ui.overlay {
        id = "help_modal",
        hidden = true,
        modal = true,
        position = "absolute",
        left = "15%",
        top = "15%",
        width = "70%",
        height = "70%",
        z_index = 40,
        border = true,
        padding = 1,
        title = " 󰣇 PAKU Cheatsheet & Keymap ",
        bg = c_surface,
        ui.column {
          grow = 1,
          gap = 1,
          ui.viewport {
            id = "help_viewport",
            grow = 1,
            show_line_numbers = false,
            soft_wrap = true,
            bg = c_bg,
            text = [[
=== PAKU HOTKEYS ===

Navigation & Views:
  1 / F1:       Switch to Search View
  2:            Switch to Updates View (yay -Qu)
  3:            Switch to Installed View (pacman -Q)
  4:            Switch to Orphans View (pacman -Qtdq)
  Ctrl+F / /:   Focus Search Input
  Escape:       Unfocus search / Close active modal

Package Actions:
  Enter:        Inspect selected package (Info)
  Space:        Toggle package mark (multi-select)
  F2:           Install selected or all marked packages
  F3:           Remove selected or all marked packages
  F4 / Ctrl+U:  Full system upgrade (yay -Syu)
  F5:           View Package Info
  F6 / Ctrl+P:  View PKGBUILD with syntax/line numbers
  F7 / Ctrl+W:  Open upstream website in default browser

General:
  ? / F1:       Toggle this Help Cheatsheet
  Ctrl+Q / Ctrl+C: Quit PAKU
]],
          },
          ui.row {
            height = 1,
            justify = "end",
            ui.button { id = "btn_help_close", text = " Close (Esc) ", on_click = "toggle_help", bg = c_primary, fg = c_surface, bold = true, height = 1 },
          },
        },
      },
    }
  end,

  actions = {
    init = function()
      host.dispatch("init", {})
    end,

    set_initial_query = function(event)
      if event and event.query then
        ui.set("search_query", event.query)
        set_busy(true)
        set_status("Searching: " .. event.query, "SEARCHING", c_cyan)
        host.dispatch("search", { query = event.query })
      end
    end,

    mode_search = function()
      update_tab_styles("search")
      ui.set("active_mode", "search")
      ui.patch("table_panel", { title = " Packages (Search) " })
      ui.focus("search_box")
      set_status("Search mode active. Type query...", "SEARCH", c_primary)
    end,

    mode_updates = function()
      update_tab_styles("updates")
      ui.set("active_mode", "updates")
      ui.patch("table_panel", { title = " Pending Updates (yay -Qu) " })
      ui.patch("pkg_table", { rows = {} })
      ui.set("selected_pkg", "")
      ui.set("selected_status", "-")
      update_action_buttons("-")
      ui.patch("inspector_panel", { title = " Inspector " })
      ui.patch("inspector_viewport", { text = "Checking for updates via yay -Qu...\nPlease wait...", show_line_numbers = false })
      set_busy(true)
      set_status("Checking for updates (yay -Qu)...", "CHECKING", c_yellow)
      host.dispatch("load_updates", {})
    end,

    refresh_current_mode = function()
      local mode = ui.get("active_mode") or "search"
      if mode == "updates" then
        mode_updates()
      elseif mode == "installed" then
        mode_installed()
      elseif mode == "orphans" then
        mode_orphans()
      else
        local q = ui.get("search_query") or ""
        if q ~= "" then
          host.dispatch("search", { query = q, immediate = true })
        end
      end
    end,

    mode_installed = function()
      update_tab_styles("installed")
      ui.set("active_mode", "installed")
      ui.patch("table_panel", { title = " Installed Packages (pacman -Q) " })
      ui.patch("pkg_table", { rows = {} })
      ui.set("selected_pkg", "")
      ui.set("selected_status", "-")
      update_action_buttons("-")
      ui.patch("inspector_panel", { title = " Inspector " })
      ui.patch("inspector_viewport", { text = "Loading installed packages...\nPlease wait...", show_line_numbers = false })
      set_busy(true)
      set_status("Loading installed packages...", "LOADING", c_green)
      host.dispatch("load_installed", {})
    end,

    mode_orphans = function()
      update_tab_styles("orphans")
      ui.set("active_mode", "orphans")
      ui.patch("table_panel", { title = " Orphan Dependencies (pacman -Qtdq) " })
      ui.patch("pkg_table", { rows = {} })
      ui.set("selected_pkg", "")
      ui.set("selected_status", "-")
      update_action_buttons("-")
      ui.patch("inspector_panel", { title = " Inspector " })
      ui.patch("inspector_viewport", { text = "Checking orphan packages...\nPlease wait...", show_line_numbers = false })
      set_busy(true)
      set_status("Checking orphan packages...", "ORPHANS", c_red)
      host.dispatch("load_orphans", {})
    end,

    on_search_change = function()
      local q = ui.get("search_query") or ""
      if string.len(q) >= 3 then
        set_busy(true)
        set_status("Searching: " .. q, "SEARCHING", c_cyan)
        host.dispatch("search", { query = q, immediate = false })
      elseif q == "" then
        set_busy(false)
        set_status("Ready", "READY", c_green)
        ui.patch("pkg_table", { rows = {} })
        ui.set("selected_pkg", "")
        ui.set("selected_status", "-")
        update_action_buttons("-")
        ui.patch("table_panel", { title = " Packages (Search) " })
      end
    end,

    on_search_submit = function()
      local q = ui.get("search_query") or ""
      if q ~= "" then
        set_busy(true)
        set_status("Searching: " .. q, "SEARCHING", c_cyan)
        host.dispatch("search", { query = q, immediate = true })
        ui.focus("pkg_table")
      end
    end,

    on_pkg_select = function(event)
      inspect_pkg(event.value, 0)
    end,

    on_pkg_change = function(event)
      inspect_pkg(event.value, 350)
    end,

    toggle_mark = function()
      local pkg = ui.get("selected_pkg")
      if not pkg or pkg == "" then return end
      if marked[pkg] then
        marked[pkg] = nil
        set_status("Unmarked " .. pkg, "UNMARKED", c_muted)
      else
        marked[pkg] = true
        set_status("Marked " .. pkg, "MARKED", c_yellow)
      end
      update_marked_status()
    end,

    show_info = function()
      local pkg = ui.get("selected_pkg")
      if not pkg or pkg == "" then return end
      ui.set("inspect_mode", "info")
      ui.patch("inspector_panel", { title = " " .. pkg .. " (Info) " })
      set_busy(true)
      host.dispatch("fetch_info", { name = pkg })
    end,

    toggle_pkgbuild = function()
      local pkg_name = ui.get("selected_pkg")
      if not pkg_name or pkg_name == "" then
        set_status("Select a package first", "WARN", c_yellow)
        return
      end
      local mode = ui.get("inspect_mode") or "info"
      if mode == "info" then
        ui.set("inspect_mode", "pkgbuild")
        ui.patch("inspector_panel", { title = " " .. pkg_name .. " (PKGBUILD) " })
        ui.patch("inspector_viewport", { text = "Fetching PKGBUILD via yay -Gp...", show_line_numbers = true })
        set_busy(true)
        host.dispatch("fetch_pkgbuild", { name = pkg_name })
      else
        ui.set("inspect_mode", "info")
        ui.patch("inspector_panel", { title = " " .. pkg_name .. " (Info) " })
        ui.patch("inspector_viewport", { text = "Loading info...", show_line_numbers = false })
        set_busy(true)
        host.dispatch("fetch_info", { name = pkg_name })
      end
    end,

    open_website = function()
      local url = ui.get("pkg_url")
      if url and url ~= "" then
        host.dispatch("open_url", { url = url })
        set_status("Opened: " .. url, "BROWSER", c_cyan)
      else
        set_status("No URL found for selected package", "WARN", c_yellow)
      end
    end,

    open_confirm_install = function()
      local status = ui.get("selected_status") or "-"
      if status == "update" or status == "pending" then
        open_confirm("Upgrade", { "yay", "-S" })
      elseif status == "installed" then
        set_status("Package is already installed", "INFO", c_cyan)
      else
        open_confirm("Install", { "yay", "-S" })
      end
    end,

    open_confirm_upgrade_pkg = function()
      open_confirm("Upgrade", { "yay", "-S" })
    end,

    open_confirm_remove = function()
      local status = ui.get("selected_status") or "-"
      if status == "-" then
        set_status("Package is not installed", "WARN", c_yellow)
        return
      end
      open_confirm("Remove", { "yay", "-Rns" })
    end,

    open_confirm_upgrade = function()
      ui.set("pending_action_cmd", { "yay", "-Syu" })
      ui.set("confirm_modal_hidden", false)
      ui.set("show_password", false)
      ui.patch("confirm_action_text", { text = "Action: Full System Upgrade (yay -Syu)" })
      ui.patch("confirm_targets_text", { text = "Upgrading all official repo and AUR packages" })
      ui.patch("confirm_sudo_badge", { text = " 󰌆 Checking sudo status... ", fg = c_muted, bold = false })
      ui.patch("sudo_password_input", { echo = "password", echo_character = "*", text = "" })
      ui.patch("btn_toggle_password", { text = " Show ", fg = c_cyan })
      ui.set("sudo_password", "")
      ui.patch("confirm_modal", { hidden = false })
      ui.focus("sudo_password_input")
      host.dispatch("check_sudo", {})
    end,

    toggle_password_visibility = function()
      local show = not (ui.get("show_password") or false)
      ui.set("show_password", show)
      if show then
        ui.patch("sudo_password_input", { echo = "normal" })
        ui.patch("btn_toggle_password", { text = " Hide ", fg = c_yellow })
      else
        ui.patch("sudo_password_input", { echo = "password", echo_character = "*" })
        ui.patch("btn_toggle_password", { text = " Show ", fg = c_cyan })
      end
      ui.focus("sudo_password_input")
    end,

    on_sudo_status = function(event)
      local active = ev_get(event, "active", false)
      ui.set("sudo_active", active)
      if active then
        ui.patch("confirm_sudo_badge", { text = " 󰌆 Sudo: ACTIVE (Session cached, password not required) ", fg = c_green, bold = true })
        ui.patch("sudo_password_input", { placeholder = "Active. Press Enter to execute or enter new password..." })
        ui.focus("btn_modal_confirm")
      else
        ui.patch("confirm_sudo_badge", { text = " 󰌆 Sudo: Password required ", fg = c_yellow, bold = false })
        ui.patch("sudo_password_input", { placeholder = "Enter root/sudo password..." })
        ui.focus("sudo_password_input")
      end
    end,

    close_confirm_modal = function()
      ui.set("confirm_modal_hidden", true)
      ui.patch("confirm_modal", { hidden = true })
      ui.focus("pkg_table")
    end,

    execute_confirmed_action = function(event)
      local cmd = ui.get("pending_action_cmd")
      if not cmd or #cmd == 0 then return end
      local sudo_pass = (event and event.value) or ui.get("sudo_password") or ""
      ui.patch("sudo_password_input", { text = "" })
      ui.set("sudo_password", "")

      ui.set("confirm_modal_hidden", true)
      ui.patch("confirm_modal", { hidden = true })
      ui.set("output_modal_hidden", false)
      ui.patch("output_modal", { hidden = false })
      ui.set("exec_running", true)
      ui.patch("exec_spinner", { hidden = false })
      ui.patch("btn_output_cancel", { hidden = false })
      ui.patch("exec_status_text", { text = "Starting: " .. table.concat(cmd, " "), fg = c_cyan })
      ui.patch("exec_output_viewport", { text = ":: Starting package manager...\n:: Command: " .. table.concat(cmd, " ") .. "\n" })
      ui.patch("exec_input", { text = "" })
      ui.set("exec_input_text", "")
      ui.focus("exec_input")
      set_status("Running command...", "BUSY", c_yellow)

      marked = {}
      update_marked_status()

      host.dispatch("run_task", {
        cmd = cmd,
        sudo_password = sudo_pass,
      })
    end,

    close_output_modal = function()
      do_close_output_modal()
    end,

    on_exec_start = function(event)
      local cmd = ev_get(event, "cmd", "")
      log_text = "$ " .. cmd .. "\n\n"
      ui.set("exec_running", true)
      reset_exec_tracker()
      ui.patch("exec_output_viewport", { text = log_text })
      ui.patch("exec_status_text", { text = "Running: " .. cmd, fg = c_cyan })
      ui.patch("exec_spinner", { hidden = false })
      ui.patch("btn_output_cancel", { hidden = false })
      ui.patch("exec_input", { text = "" })
      ui.set("exec_input_text", "")
      ui.focus("exec_input")
    end,

    on_exec_chunk = function(event)
      local raw = ev_get(event, "chunk", "")
      if raw == "" then return end
      local chunk = clean_terminal_chunk(raw)
      log_text = log_text .. chunk
      if #log_text > 65536 then
        log_text = string.sub(log_text, #log_text - 65536)
      end
      ui.patch("exec_output_viewport", { text = log_text })
      parse_chunk_progress(raw)
    end,

    on_exec_progress = function(event)
      local pct = ev_get(event, "percent", 0.0)
      if pct > exec_tracker.progress then
        exec_tracker.progress = pct
        ui.patch("exec_progress", { percent = pct })
      end
    end,

    init_test_mode = function(event)
      local rows = (event and event.rows) or {
        { "extra", "neovim", "0.10.2-1", "installed", "-" },
        { "extra", "ripgrep", "14.1.0-1", "installed", "-" },
        { "aur", "visual-studio-code-bin", "1.95.1-1", "-", "+1450 48.2" },
        { "aur", "hyprland-git", "0.45.0.r20-1", "-", "+820 22.5" },
        { "aur", "waybar-hyprland-git", "0.10.4.r15-1", "-", "+410 12.1" },
        { "extra", "alacritty", "0.13.2-1", "installed", "-" },
        { "extra", "fastfetch", "2.28.0-1", "-", "-" },
        { "aur", "yay", "12.4.2-1", "installed", "+3200 89.0" },
        { "extra", "starship", "1.21.1-1", "installed", "-" },
        { "aur", "spotify", "1.2.48-1", "-", "+950 15.3" }
      }
      ui.patch("table_panel", { title = " Packages (Test Simulation Mode) " })
      ui.patch("pkg_table", { rows = rows })
      set_status("PAKU Test Mode. F2 to simulate install with progress bar", "TEST", c_yellow)
    end,

    on_exec_done = function(event)
      local code = ev_get(event, "exitCode", 0)
      exec_tracker.active = false
      exec_tracker.download_active = false
      ui.set("exec_running", false)
      ui.patch("exec_spinner", { hidden = true })
      ui.patch("btn_output_cancel", { hidden = true })
      if code == 0 then
        exec_tracker.progress = 1.0
        ui.patch("exec_progress", { percent = 1.0 })
        ui.patch("exec_status_text", { text = "✔ Operation completed! Auto-closing in 3s... (Esc to close now)", fg = c_green })
        set_status("Operation succeeded", "SUCCESS", c_green)
      else
        ui.patch("exec_status_text", { text = "✘ Operation finished with code " .. tostring(code), fg = c_red })
        set_status("Operation exit code: " .. tostring(code), "WARN", c_yellow)
      end
      ui.focus("btn_output_close")

      local mode = ui.get("active_mode") or "search"
      if mode == "updates" then
        host.dispatch("load_updates", {})
      elseif mode == "installed" then
        host.dispatch("load_installed", {})
      elseif mode == "orphans" then
        host.dispatch("load_orphans", {})
      else
        local q = ui.get("search_query")
        if q and q ~= "" then
          host.dispatch("search", { query = q })
        end
      end
    end,

    on_exec_countdown = function(event)
      local s = ev_get(event, "seconds", 0)
      if ui.get("output_modal_hidden") then return end
      if s > 0 then
        ui.patch("exec_status_text", {
          text = "✔ Operation completed! Auto-closing in " .. tostring(s) .. "s... (Esc to close now)",
          fg = c_green,
        })
      end
    end,

    auto_close_modal = function()
      if not ui.get("output_modal_hidden") and not ui.get("exec_running") then
        do_close_output_modal()
      end
    end,

    send_prompt_yes = function()
      host.dispatch("exec_stdin", { input = "y\n" })
      ui.focus("exec_input")
    end,

    send_prompt_no = function()
      host.dispatch("exec_stdin", { input = "n\n" })
      ui.focus("exec_input")
    end,

    send_prompt_enter = function()
      host.dispatch("exec_stdin", { input = "\n" })
      ui.focus("exec_input")
    end,

    submit_exec_input = function()
      local val = ui.get("exec_input_text") or ""
      host.dispatch("exec_stdin", { input = val .. "\n" })
      ui.patch("exec_input", { text = "" })
      ui.set("exec_input_text", "")
      ui.focus("exec_input")
    end,

    cancel_exec = function()
      host.dispatch("exec_cancel", {})
      ui.patch("exec_status_text", { text = "Cancelling operation...", fg = c_yellow })
    end,

    handle_escape = function()
      if not ui.get("confirm_modal_hidden") then
        ui.patch("confirm_modal", { hidden = true })
        ui.set("confirm_modal_hidden", true)
        ui.focus("pkg_table")
        return
      end
      if not ui.get("help_modal_hidden") then
        ui.patch("help_modal", { hidden = true })
        ui.set("help_modal_hidden", true)
        ui.focus("pkg_table")
        return
      end
      if not ui.get("output_modal_hidden") then
        if ui.get("exec_running") then
          host.dispatch("exec_cancel", {})
        else
          ui.patch("output_modal", { hidden = true })
          ui.set("output_modal_hidden", true)
          ui.focus("pkg_table")
        end
        return
      end
      ui.focus("pkg_table")
    end,

    toggle_help = function()
      local is_hidden = ui.get("help_modal_hidden")
      if is_hidden == nil then is_hidden = true end
      if is_hidden then
        ui.set("help_modal_hidden", false)
        ui.patch("help_modal", { hidden = false })
        ui.focus("btn_help_close")
      else
        ui.set("help_modal_hidden", true)
        ui.patch("help_modal", { hidden = true })
        ui.focus("pkg_table")
      end
    end,

    search_done = function(event)
      local partial = ev_get(event, "partial", false)
      if not partial then
        set_busy(false)
      end
      if ui.get("active_mode") ~= "search" then return end
      local rows = ev_get(event, "rows")
      local count = ev_get(event, "count", rows and #rows or 0)
      if rows and #rows > 0 then
        ui.patch("pkg_table", { rows = rows })
        select_first_pkg(rows)
        if partial then
          set_status("Found " .. tostring(count) .. " repo packages (searching AUR...)", "SEARCHING", c_cyan)
        else
          set_status("Found " .. tostring(count) .. " packages", "DONE", c_green)
        end
      else
        if not partial then
          if rows then ui.patch("pkg_table", { rows = {} }) end
          ui.set("selected_pkg", "")
          ui.set("selected_status", "-")
          update_action_buttons("-")
          ui.patch("inspector_panel", { title = " Inspector " })
          ui.patch("inspector_viewport", { text = "No packages found for query.", show_line_numbers = false })
          set_status("No packages found", "EMPTY", c_muted)
        end
      end
    end,

    updates_done = function(event)
      set_busy(false)
      if ui.get("active_mode") ~= "updates" then return end
      local rows = ev_get(event, "rows")
      local count = ev_get(event, "count", rows and #rows or 0)
      if rows then
        ui.patch("pkg_table", { rows = rows })
        if count > 0 then
          select_first_pkg(rows)
          set_status(tostring(count) .. " updates pending (Press 'u' to upgrade all)", "UPDATES", c_yellow)
          ui.focus("pkg_table")
        else
          ui.set("selected_pkg", "")
          ui.set("selected_status", "-")
          update_action_buttons("-")
          ui.patch("inspector_panel", { title = " Inspector " })
          ui.patch("inspector_viewport", { text = "System is up to date. No pending updates found.", show_line_numbers = false })
          set_status("System is up to date (0 updates)", "UP TO DATE", c_green)
        end
      else
        set_status("Failed to load updates", "ERROR", c_red)
      end
    end,

    installed_done = function(event)
      set_busy(false)
      if ui.get("active_mode") ~= "installed" then return end
      local rows = ev_get(event, "rows")
      local count = ev_get(event, "count", rows and #rows or 0)
      if rows then
        ui.patch("pkg_table", { rows = rows })
        if count > 0 then
          select_first_pkg(rows)
        else
          ui.set("selected_pkg", "")
          ui.set("selected_status", "-")
          update_action_buttons("-")
        end
        set_status("Total installed: " .. tostring(count), "INSTALLED", c_green)
      end
    end,

    orphans_done = function(event)
      set_busy(false)
      if ui.get("active_mode") ~= "orphans" then return end
      local rows = ev_get(event, "rows")
      local count = ev_get(event, "count", rows and #rows or 0)
      if rows then
        ui.patch("pkg_table", { rows = rows })
        if count > 0 then
          select_first_pkg(rows)
        else
          ui.set("selected_pkg", "")
          ui.set("selected_status", "-")
          update_action_buttons("-")
          ui.patch("inspector_panel", { title = " Inspector " })
          ui.patch("inspector_viewport", { text = "No orphan packages found on system.", show_line_numbers = false })
        end
        set_status(count > 0 and (tostring(count) .. " orphan packages found") or "No orphan packages", "ORPHANS", count > 0 and c_red or c_green)
      end
    end,

    info_done = function(event)
      set_busy(false)
      if event.info then
        ui.patch("inspector_viewport", { text = event.info, show_line_numbers = false })
        if event.url then
          ui.set("pkg_url", event.url)
        end
        set_status("Details: " .. (event.name or ""), "READY", c_green)
      end
    end,

    pkgbuild_done = function(event)
      set_busy(false)
      if event.pkgbuild then
        ui.patch("inspector_viewport", { text = event.pkgbuild, show_line_numbers = true })
        set_status("PKGBUILD: " .. (event.name or ""), "READY", c_cyan)
      end
    end,

    focus_search = function()
      ui.focus("search_box")
    end,
  },

  keymap = {
    ["F1"] = "mode_search",
    ["Alt+1"] = "mode_search",
    ["Alt+2"] = "mode_updates",
    ["Alt+3"] = "mode_installed",
    ["Alt+4"] = "mode_orphans",
    ["Ctrl+1"] = "mode_search",
    ["Ctrl+2"] = "mode_updates",
    ["Ctrl+3"] = "mode_installed",
    ["Ctrl+4"] = "mode_orphans",
    ["F2"] = "open_confirm_install",
    ["F3"] = "open_confirm_remove",
    ["F4"] = "open_confirm_upgrade",
    ["F5"] = "show_info",
    ["F6"] = "toggle_pkgbuild",
    ["F7"] = "open_website",
    ["Ctrl+F"] = "focus_search",
    ["Ctrl+U"] = "open_confirm_upgrade",
    ["Ctrl+P"] = "toggle_pkgbuild",
    ["Ctrl+W"] = "open_website",
    ["Escape"] = "handle_escape",
  },
}
