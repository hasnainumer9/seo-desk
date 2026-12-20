package main

import (
	"strconv"
	"strings"
)

type robotRule struct {
	allow bool
	path  string
}
type robotGroup struct {
	agents []string
	rules  []robotRule
	delay  float64
}
type Robots struct {
	groups   []robotGroup
	Sitemaps []string
}

func parseRobots(txt string) *Robots {
	r := &Robots{}
	var cur *robotGroup
	lastWasAgent := false
	for _, line := range strings.Split(strings.TrimPrefix(txt, "\ufeff"), "\n") {
		if i := strings.Index(line, "#"); i >= 0 {
			line = line[:i]
		}
		k, v, ok := strings.Cut(strings.TrimSpace(line), ":")
		if !ok {
			continue
		}
		k, v = strings.ToLower(strings.TrimSpace(k)), strings.TrimSpace(v)
		switch k {
		case "user-agent":
			if !lastWasAgent {
				r.groups = append(r.groups, robotGroup{})
				cur = &r.groups[len(r.groups)-1]
			}
			cur.agents = append(cur.agents, strings.ToLower(v))
			lastWasAgent = true
			continue
		case "sitemap":
			r.Sitemaps = append(r.Sitemaps, v)
			continue
		case "allow", "disallow":
			if cur != nil && v != "" {
				cur.rules = append(cur.rules, robotRule{k == "allow", v})
			}
		case "crawl-delay":
			if cur != nil {
				cur.delay, _ = strconv.ParseFloat(v, 64)
			}
		}
		lastWasAgent = false
	}
	return r
}

// rulesFor merges every group naming the agent, or the * groups when none does.
func (r *Robots) rulesFor(agent string) (rules []robotRule, delay float64) {
	for _, want := range []string{strings.ToLower(agent), "*"} {
		found := false
		for _, g := range r.groups {
			for _, a := range g.agents {
				if a == want {
					found = true
					rules = append(rules, g.rules...)
					if g.delay > delay {
						delay = g.delay
					}
					break
				}
			}
		}
		if found {
			return
		}
	}
	return
}

func robotsAllowed(rules []robotRule, path string) bool {
	best, allow := -1, true
	for _, r := range rules {
		if robotMatch(r.path, path) {
			if n := len(r.path); n > best || (n == best && r.allow) {
				best, allow = n, r.allow
			}
		}
	}
	return allow
}

func robotMatch(pat, path string) bool {
	end := strings.HasSuffix(pat, "$")
	pat = strings.TrimSuffix(pat, "$")
	parts := strings.Split(pat, "*")
	if !strings.HasPrefix(path, parts[0]) {
		return false
	}
	rest := path[len(parts[0]):]
	for i, p := range parts[1:] {
		if end && i == len(parts)-2 {
			return strings.HasSuffix(rest, p)
		}
		j := strings.Index(rest, p)
		if j < 0 {
			return false
		}
		rest = rest[j+len(p):]
	}
	return !end || rest == ""
}
