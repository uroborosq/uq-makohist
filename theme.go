package main

import (
	"fmt"
	"sort"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

type theme struct {
	Base       lipgloss.Color // text drawn on accent/app-colored badges
	SelBg      lipgloss.Color // selected list item background
	Surface    lipgloss.Color // borders, separators, key badges
	Dim        lipgloss.Color
	Sub        lipgloss.Color
	Text       lipgloss.Color
	TextBright lipgloss.Color
	Accent     lipgloss.Color
	Green      lipgloss.Color
	Red        lipgloss.Color
	Yellow     lipgloss.Color
	Apps       []lipgloss.Color // per-application colors
}

const defaultTheme = "gruvbox-material"

var themes = map[string]theme{
	// sainnhe/gruvbox-material, dark, medium background, "material" foreground.
	"gruvbox-material": {
		Base:       "#282828",
		SelBg:      "#3c3836",
		Surface:    "#5a524c",
		Dim:        "#928374",
		Sub:        "#a89984",
		Text:       "#d4be98",
		TextBright: "#ddc7a1",
		Accent:     "#e78a4e",
		Green:      "#a9b665",
		Red:        "#ea6962",
		Yellow:     "#d8a657",
		Apps: []lipgloss.Color{
			"#7daea3", "#d3869b", "#a9b665", "#e78a4e",
			"#89b482", "#d8a657", "#ea6962", "#a89984",
		},
	},
	"catppuccin-mocha": {
		Base:       "#1e1e2e",
		SelBg:      "#313244",
		Surface:    "#45475a",
		Dim:        "#6c7086",
		Sub:        "#a6adc8",
		Text:       "#cdd6f4",
		TextBright: "#eff1f5",
		Accent:     "#cba6f7",
		Green:      "#a6e3a1",
		Red:        "#f38ba8",
		Yellow:     "#f9e2af",
		Apps: []lipgloss.Color{
			"#89b4fa", "#f5c2e7", "#a6e3a1", "#fab387", "#94e2d5",
			"#f9e2af", "#b4befe", "#eba0ac", "#74c7ec", "#cba6f7",
		},
	},
}

// Active palette; set by applyTheme before the UI starts.
var (
	cBase, cSelBg, cSurface, cDim, cSub, cText, cTextBright lipgloss.Color
	cAccent, cGreen, cRed, cYellow                          lipgloss.Color
	appPalette                                              []lipgloss.Color
)

func init() { _ = applyTheme(defaultTheme) }

func themeNames() []string {
	names := make([]string, 0, len(themes))
	for k := range themes {
		names = append(names, k)
	}
	sort.Strings(names)
	return names
}

func applyTheme(name string) error {
	t, ok := themes[strings.ToLower(strings.TrimSpace(name))]
	if !ok {
		return fmt.Errorf("unknown theme %q (available: %s)", name, strings.Join(themeNames(), ", "))
	}
	cBase, cSelBg, cSurface = t.Base, t.SelBg, t.Surface
	cDim, cSub, cText, cTextBright = t.Dim, t.Sub, t.Text, t.TextBright
	cAccent, cGreen, cRed, cYellow = t.Accent, t.Green, t.Red, t.Yellow
	appPalette = t.Apps
	return nil
}
