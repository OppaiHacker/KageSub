package tui

import "github.com/charmbracelet/lipgloss"

// A calm, moody palette fitting "Kage" (shadow): teal/sky accents on slate,
// amber for emphasis. Deliberately not the purple-gradient-on-dark cliche.
var (
	colAccent  = lipgloss.Color("#5EEAD4") // teal
	colAccent2 = lipgloss.Color("#38BDF8") // sky
	colAmber   = lipgloss.Color("#FBBF24")
	colGreen   = lipgloss.Color("#34D399")
	colRed     = lipgloss.Color("#F87171")
	colMuted   = lipgloss.Color("#94A3B8")
	colFaint   = lipgloss.Color("#64748B")
	colBorder  = lipgloss.Color("#334155")
	colText    = lipgloss.Color("#E2E8F0")
)

var (
	styleTitle = lipgloss.NewStyle().Bold(true).Foreground(colAccent)
	styleKanji = lipgloss.NewStyle().Bold(true).Foreground(colAccent2)
	styleTag   = lipgloss.NewStyle().Foreground(colFaint).Italic(true)

	styleHeading = lipgloss.NewStyle().Bold(true).Foreground(colText)
	styleMuted   = lipgloss.NewStyle().Foreground(colMuted)
	styleFaint   = lipgloss.NewStyle().Foreground(colFaint)

	styleSelected = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#0F172A")).Background(colAccent)
	styleCursor   = lipgloss.NewStyle().Foreground(colAccent).Bold(true)
	styleItem     = lipgloss.NewStyle().Foreground(colText)

	styleErr     = lipgloss.NewStyle().Foreground(colRed).Bold(true)
	styleWarn    = lipgloss.NewStyle().Foreground(colAmber)
	styleOK      = lipgloss.NewStyle().Foreground(colGreen).Bold(true)
	styleHelp    = lipgloss.NewStyle().Foreground(colFaint)
	styleKey     = lipgloss.NewStyle().Foreground(colAccent2).Bold(true)
	styleBadge   = lipgloss.NewStyle().Foreground(lipgloss.Color("#0F172A")).Background(colAccent2).Padding(0, 1).Bold(true)

	stylePanel = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(colBorder).
			Padding(1, 2)

	styleSrc = lipgloss.NewStyle().Foreground(colFaint)
	styleDst = lipgloss.NewStyle().Foreground(colText)

	styleBanner    = lipgloss.NewStyle().Foreground(colAccent).Bold(true)
	styleStatusOn  = lipgloss.NewStyle().Foreground(colGreen).Bold(true)
	styleStatusOff = lipgloss.NewStyle().Foreground(colRed).Bold(true)
)

// bannerLines is the startup splash logo ("KAGESUB", Calvin S figlet — box
// drawing only, so it survives a double-quoted Go literal without escaping).
var bannerLines = []string{
	"╦╔═╔═╗╔═╗╔═╗╔═╗╦ ╦╔╗ ",
	"╠╩╗╠═╣║ ╦╠═ ╚═╗║ ║╠╩╗",
	"╩ ╩╩ ╩╚═╝╚═╝╚═╝╚═╝╚═╝",
}

// shell wraps a screen in consistent outer padding (esp-style chrome).
func shell(s string) string {
	return lipgloss.NewStyle().Padding(1, 2).Render(s)
}

// helpBar renders a faint key hints line.
func helpBar(pairs ...[2]string) string {
	out := ""
	for i, p := range pairs {
		if i > 0 {
			out += styleFaint.Render("  •  ")
		}
		out += styleKey.Render(p[0]) + " " + styleHelp.Render(p[1])
	}
	return out
}
