package tuihost

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/VintlGvard/LugoTUI/tui"
)

type card struct {
	name, text, raw, url string
	deps                 []string
	index                int
}

func parseCard(name, raw, url string) card {
	c := card{name: name, raw: raw, url: url}
	fields := map[string]string{}
	var last string
	for line := range strings.SplitSeq(raw, "\n") {
		if line == "" {
			last = ""
			continue
		}
		if line[0] == ' ' || line[0] == '\t' {
			if last != "" {
				fields[last] += " " + strings.TrimSpace(line)
			}
			continue
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		last = strings.TrimSpace(k)
		fields[last] = strings.TrimSpace(v)
	}
	if fields["Name"] == "" {
		c.text = raw
		return c
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s  %s\n%s\n", name, fields["Version"], fields["Description"])
	for _, key := range []string{"Repository", "Installed Size", "Download Size", "Install Reason", "Install Date", "Licenses", "Architecture", "URL", "Depends On", "Required By", "Optional Deps", "Conflicts With", "Provides"} {
		v := fields[key]
		if v == "" || v == "None" {
			continue
		}
		if key == "Depends On" || key == "Required By" || key == "Optional Deps" {
			b.WriteString("\n")
		}
		fmt.Fprintf(&b, "%s: %s\n", key, v)
		if key == "Depends On" {
			for dep := range strings.FieldsSeq(v) {
				if i := strings.IndexAny(dep, "<=>"); i >= 0 {
					dep = dep[:i]
				}
				if dep != "" {
					c.deps = append(c.deps, dep)
				}
			}
		}
	}
	c.text = b.String()
	return c
}

func (r *Runner) drawCard(rt *tui.Runtime) {
	c := r.card
	text := c.text
	if len(r.parents) == 0 {
		if r.current.Installed != "" && r.current.Installed != r.current.Ver {
			text = "Installed: " + r.current.Installed + " → " + r.current.Ver + "\n" + text
		}
		if r.current.Metadata != "" {
			text = r.current.Metadata + "\n\n" + text
		}
	}
	if r.rawInfo {
		text = c.raw
	}
	title := " " + c.name + " (Info) "
	if len(r.parents) > 0 {
		title = " " + c.name + " · Backspace to return "
	}
	_ = rt.Patch("inspector_panel", map[string]any{"title": title})
	_ = rt.Patch("inspector_viewport", map[string]any{"text": text, "soft_wrap": true, "show_line_numbers": false})
	r.pkgURL = c.url
	r.dependencyHint(rt)
}

func (r *Runner) dependencyHint(rt *tui.Runtime) {
	c := r.card
	show := len(c.deps) > 0 && r.inspectMode == "info"
	hint := ""
	if show {
		hint = fmt.Sprintf("[ ] %d/%d · d %s", c.index+1, len(c.deps), c.deps[c.index])
	}
	_ = rt.Patch("dependency_hint", map[string]any{"hidden": !show, "text": hint})
}

func (r *Runner) moveDependency(rt *tui.Runtime, delta int) {
	n := len(r.card.deps)
	if n == 0 || r.inspectMode != "info" {
		return
	}
	r.card.index = (r.card.index + delta + n) % n
	r.dependencyHint(rt)
}

func (r *Runner) followDependency(rt *tui.Runtime) {
	if r.inspectMode != "info" || len(r.card.deps) == 0 || len(r.parents) >= 32 {
		return
	}
	name := r.card.deps[r.card.index]
	r.parents = append(r.parents, r.card)
	r.card = card{name: name}
	r.rawInfo = false
	r.pkgURL = ""
	r.updateActionButtons(rt)
	r.drawCard(rt)
	_ = rt.Patch("inspector_viewport", map[string]any{"text": "Reading " + name + "…"})
	if r.cfg.TestMode {
		r.dependencyDone(rt, map[string]any{"name": name, "info": "Name : " + name + "\nVersion : 1\nDescription : Demo dependency"})
		return
	}
	_, _ = rt.StartTaskNamed("dependency", "dependency_done", func(ctx context.Context) (map[string]any, error) {
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		d, err := r.mgr.Details(ctx, name, "local")
		if err != nil && ctx.Err() == nil {
			d, err = r.mgr.GetDetails(ctx, name)
		}
		if err != nil {
			d.Info = err.Error()
		}
		return map[string]any{"name": name, "info": d.Info, "url": d.URL}, nil
	})
}

func (r *Runner) dependencyDone(rt *tui.Runtime, p any) {
	if len(r.parents) == 0 || payloadString(p, "name", "") != r.card.name {
		return
	}
	r.card = parseCard(r.card.name, payloadString(p, "info", ""), payloadString(p, "url", ""))
	r.drawCard(rt)
	_ = rt.ScrollTo("inspector_viewport", 0)
}

func (r *Runner) backDependency(rt *tui.Runtime) bool {
	n := len(r.parents)
	if n == 0 {
		return false
	}
	rt.CancelTaskNamed("dependency")
	r.card = r.parents[n-1]
	r.parents = r.parents[:n-1]
	r.rawInfo = false
	r.drawCard(rt)
	r.updateActionButtons(rt)
	_ = rt.ScrollTo("inspector_viewport", 0)
	return true
}

func (r *Runner) resetDetails(rt *tui.Runtime) {
	rt.CancelTaskNamed("dependency")
	r.card = card{}
	r.parents = nil
	r.rawInfo = false
	r.recipe = ""
	r.hits = nil
	_ = rt.Patch("find_box", map[string]any{"hidden": true})
	_ = rt.Patch("dependency_hint", map[string]any{"hidden": true})
	_ = rt.Patch("inspector_viewport", map[string]any{"soft_wrap": true})
	_ = rt.ScrollTo("inspector_viewport", 0, 0)
}

func (r *Runner) findRecipe(rt *tui.Runtime, query string) {
	r.hits = nil
	query = strings.ToLower(strings.TrimSpace(query))
	if query != "" {
		line := 0
		for s := range strings.SplitSeq(r.recipe, "\n") {
			if strings.Contains(strings.ToLower(s), query) {
				r.hits = append(r.hits, line)
			}
			line++
		}
	}
	r.hit = 0
	r.stepHit(rt, 0)
}

func (r *Runner) stepHit(rt *tui.Runtime, step int) {
	if r.inspectMode != "pkgbuild" {
		return
	}
	n := len(r.hits)
	if n == 0 {
		setStatus(rt, "No matching lines", "FIND", cYellow)
		return
	}
	r.hit = (r.hit + step + n) % n
	line := r.hits[r.hit]
	_ = rt.ScrollTo("inspector_viewport", 0, line)
	_ = rt.Patch("inspector_panel", map[string]any{"title": fmt.Sprintf(" PKGBUILD · %d/%d · line %d ", r.hit+1, n, line+1)})
}
