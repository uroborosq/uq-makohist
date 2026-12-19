package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

type Action struct {
	Key   string
	Label string
}

type Notification struct {
	ID           int
	AppName      string
	AppIcon      string
	Category     string
	DesktopEntry string
	Summary      string
	Body         string
	Urgency      string
	Actions      []Action
	Active       bool // still shown on screen (makoctl list), not only in history

	search string // lowercase haystack for filtering
}

func runMakoctl(args ...string) ([]byte, error) {
	cmd := exec.Command("makoctl", args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return nil, fmt.Errorf("makoctl %s: %s", strings.Join(args, " "), msg)
		}
		return nil, fmt.Errorf("makoctl %s: %w", strings.Join(args, " "), err)
	}
	return out, nil
}

// fetchNotifications returns active + history notifications, newest first.
func fetchNotifications() ([]Notification, error) {
	histRaw, herr := runMakoctl("history", "-j")
	actRaw, aerr := runMakoctl("list", "-j")
	if herr != nil && aerr != nil {
		return nil, herr
	}

	byID := map[int]Notification{}
	if herr == nil {
		hist, err := parseNotifications(histRaw)
		if err != nil {
			return nil, err
		}
		for _, n := range hist {
			byID[n.ID] = n
		}
	}
	if aerr == nil {
		act, err := parseNotifications(actRaw)
		if err != nil {
			return nil, err
		}
		for _, n := range act {
			n.Active = true
			byID[n.ID] = n
		}
	}

	out := make([]Notification, 0, len(byID))
	for _, n := range byID {
		out = append(out, n)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID > out[j].ID })
	return out, nil
}

// parseNotifications understands both the plain JSON emitted by modern mako
// and the older D-Bus style ({"type": "aa{sv}", "data": [[{...}]]}).
func parseNotifications(data []byte) ([]Notification, error) {
	data = bytes.TrimSpace(data)
	if len(data) == 0 {
		return nil, nil
	}

	var raw []map[string]any
	if data[0] == '[' {
		if err := json.Unmarshal(data, &raw); err != nil {
			return nil, fmt.Errorf("parse makoctl output: %w", err)
		}
	} else {
		var old struct {
			Data [][]map[string]any `json:"data"`
		}
		if err := json.Unmarshal(data, &old); err != nil {
			return nil, fmt.Errorf("parse makoctl output: %w", err)
		}
		if len(old.Data) == 0 {
			return nil, errors.New("unexpected makoctl output")
		}
		raw = old.Data[0]
	}

	out := make([]Notification, 0, len(raw))
	for _, m := range raw {
		out = append(out, fromMap(m))
	}
	return out, nil
}

// unwrap strips the {"type": ..., "data": ...} envelope of the old format.
func unwrap(v any) any {
	if m, ok := v.(map[string]any); ok {
		if d, ok := m["data"]; ok {
			if _, ok := m["type"]; ok {
				return d
			}
		}
	}
	return v
}

func field(m map[string]any, keys ...string) any {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			return unwrap(v)
		}
	}
	return nil
}

func str(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	case nil:
		return ""
	default:
		return fmt.Sprint(t)
	}
}

func fromMap(m map[string]any) Notification {
	n := Notification{
		AppName:      sanitize(str(field(m, "app_name", "app-name"))),
		AppIcon:      sanitize(str(field(m, "app_icon", "app-icon"))),
		Category:     sanitize(str(field(m, "category"))),
		DesktopEntry: sanitize(str(field(m, "desktop_entry", "desktop-entry"))),
		Summary:      cleanText(str(field(m, "summary"))),
		Body:         cleanText(str(field(m, "body"))),
	}
	if f, ok := field(m, "id").(float64); ok {
		n.ID = int(f)
	}
	switch u := field(m, "urgency").(type) {
	case string:
		n.Urgency = u
	case float64:
		n.Urgency = [...]string{"low", "normal", "critical"}[min(max(int(u), 0), 2)]
	}
	if n.Urgency == "" {
		n.Urgency = "normal"
	}

	if acts, ok := field(m, "actions").(map[string]any); ok {
		for k, v := range acts {
			n.Actions = append(n.Actions, Action{Key: sanitize(k), Label: cleanText(str(unwrap(v)))})
		}
		sort.Slice(n.Actions, func(i, j int) bool {
			a, b := n.Actions[i], n.Actions[j]
			if (a.Key == "default") != (b.Key == "default") {
				return a.Key == "default"
			}
			return a.Key < b.Key
		})
	}

	n.search = strings.ToLower(strings.Join([]string{n.AppName, n.Summary, n.Body, n.DesktopEntry}, "\n"))
	return n
}

var tagRe = regexp.MustCompile(`<[^<>]*>`)

// cleanText turns notification markup into plain, terminal-safe text.
func cleanText(s string) string {
	s = tagRe.ReplaceAllString(s, "") // real markup is unescaped; literal '<' arrives as &lt;
	s = html.UnescapeString(s)
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\t", "  ")
	s = sanitize(s)

	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRightFunc(l, unicode.IsSpace)
	}
	return strings.Trim(strings.Join(lines, "\n"), "\n ")
}

// sanitize drops control characters so notification text cannot inject
// escape sequences into the terminal.
func sanitize(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' {
			return r
		}
		if unicode.IsControl(r) || r == ' ' || r == ' ' {
			return -1
		}
		return r
	}, s)
}
