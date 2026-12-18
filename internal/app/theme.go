package app

import (
	"math"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// palette is one appearance's colors, for the whole window: its surfaces and
// ink, and the glass of the search field, the dock, pills and cards.
type palette struct {
	dark                bool
	bgHex               string // the window's, shown as it resizes
	bg, raised, popover ui.Color
	well                ui.Color // where a cover shows once loaded
	text, muted, faint  ui.Color
	strong              ui.Color // ink marking what is chosen
	hairline            ui.Color
	hover, press        ui.Color
	accent              ui.Color

	searchTint, searchFocus, searchBorder, focusBorder, searchInset, searchShadow ui.Color
	dockTint, dockBorder, dockInset, dockShadow, dockActiveBg, dockHoverBg        ui.Color
	pillBg, pillHoverBg, pillBorder                                               ui.Color
	tabActiveBg, tabActiveBd, tabHoverBg                                          ui.Color
	cardBorder, cardHoverBd, cardShadow                                           ui.Color
	popoverBd, popoverHover                                                       ui.Color
}

var (
	lightPal = palette{
		bgHex:        "#f5f7fb",
		bg:           ui.Hex("#f5f7fb"),
		raised:       ui.Hex("#ffffff"),
		popover:      ui.Hex("#ffffff"),
		well:         ui.Hex("#e4e7ee"),
		text:         ui.RGBA(17, 20, 30, 0.92),
		muted:        ui.RGBA(17, 20, 30, 0.56),
		faint:        ui.RGBA(17, 20, 30, 0.38),
		strong:       ui.Hex("#11141e"),
		hairline:     ui.RGBA(17, 20, 30, 0.08),
		hover:        ui.RGBA(15, 23, 42, 0.05),
		press:        ui.RGBA(15, 23, 42, 0.08),
		accent:       ui.Hex("#fe2c55"),
		searchTint:   ui.Hex("#ffffff"),
		searchFocus:  ui.Hex("#ffffff"),
		searchBorder: ui.RGBA(15, 23, 42, 0.09),
		focusBorder:  ui.RGBA(15, 23, 42, 0.24),
		searchInset:  ui.RGBA(255, 255, 255, 1),
		searchShadow: ui.RGBA(15, 23, 42, 0.09),
		dockTint:     ui.RGBA(255, 255, 255, 0.92),
		dockBorder:   ui.RGBA(15, 23, 42, 0.08),
		dockInset:    ui.RGBA(255, 255, 255, 1),
		dockShadow:   ui.RGBA(15, 23, 42, 0.08),
		dockActiveBg: ui.RGBA(15, 23, 42, 0.08),
		dockHoverBg:  ui.RGBA(15, 23, 42, 0.05),
		pillBg:       ui.RGBA(255, 255, 255, 0.88),
		pillHoverBg:  ui.Hex("#ffffff"),
		pillBorder:   ui.RGBA(15, 23, 42, 0.08),
		tabActiveBg:  ui.Hex("#ffffff"),
		tabActiveBd:  ui.RGBA(15, 23, 42, 0.09),
		tabHoverBg:   ui.RGBA(15, 23, 42, 0.045),
		cardBorder:   ui.RGBA(15, 23, 42, 0.08),
		cardHoverBd:  ui.RGBA(15, 23, 42, 0.22),
		cardShadow:   ui.RGBA(15, 23, 42, 0.16),
		popoverBd:    ui.RGBA(15, 23, 42, 0.10),
		popoverHover: ui.RGBA(15, 23, 42, 0.05),
	}

	darkPal = palette{
		dark:         true,
		bgHex:        "#000000",
		bg:           ui.Hex("#000000"),
		raised:       ui.Hex("#15161c"),
		popover:      ui.Hex("#1b1c23"),
		well:         ui.Hex("#15161c"),
		text:         ui.RGBA(255, 255, 255, 0.94),
		muted:        ui.RGBA(255, 255, 255, 0.56),
		faint:        ui.RGBA(255, 255, 255, 0.34),
		strong:       white,
		hairline:     ui.RGBA(255, 255, 255, 0.08),
		hover:        ui.RGBA(255, 255, 255, 0.06),
		press:        ui.RGBA(255, 255, 255, 0.1),
		accent:       ui.Hex("#fe2c55"),
		searchTint:   ui.Hex("#08090d"),
		searchFocus:  ui.Hex("#0c0d13"),
		searchBorder: ui.RGBA(255, 255, 255, 0.16),
		focusBorder:  ui.RGBA(255, 255, 255, 0.40),
		searchInset:  ui.RGBA(255, 255, 255, 0.10),
		searchShadow: ui.RGBA(135, 165, 240, 0.14),
		dockTint:     ui.RGBA(18, 19, 25, 0.92),
		dockBorder:   ui.RGBA(255, 255, 255, 0.09),
		dockInset:    ui.RGBA(255, 255, 255, 0.08),
		dockShadow:   ui.RGBA(0, 0, 0, 0.85),
		dockActiveBg: ui.RGBA(255, 255, 255, 0.12),
		dockHoverBg:  ui.RGBA(255, 255, 255, 0.07),
		pillBg:       ui.RGBA(255, 255, 255, 0.05),
		pillHoverBg:  ui.RGBA(255, 255, 255, 0.11),
		pillBorder:   ui.RGBA(255, 255, 255, 0.10),
		tabActiveBg:  ui.RGBA(255, 255, 255, 0.11),
		tabActiveBd:  ui.RGBA(255, 255, 255, 0.20),
		tabHoverBg:   ui.RGBA(255, 255, 255, 0.06),
		cardBorder:   ui.RGBA(255, 255, 255, 0.10),
		cardHoverBd:  ui.RGBA(255, 255, 255, 0.36),
		cardShadow:   ui.RGBA(0, 0, 0, 0.70),
		popoverBd:    ui.RGBA(255, 255, 255, 0.12),
		popoverHover: ui.RGBA(255, 255, 255, 0.07),
	}
)

var (
	douyinAccent  = ui.Hex("#fe2c55")
	hongguoAccent = ui.Hex("#ff4d3d")
	biliAccent    = ui.Hex("#fb7299")
	neteaseAccent = ui.Hex("#ec4141")
	fanqieAccent  = ui.Hex("#fa541c")
	wereadAccent  = ui.Hex("#1b88ee")
)

// paletteFor returns the window palette for the given appearance and app mode
// without mutating lightPal or darkPal. Every mode shares one ground (pure
// black when dark), so switching modes never shifts it; each has its own
// accent only.
func paletteFor(dark bool, mode appMode) palette {
	p := onOff(dark, darkPal, lightPal)
	switch mode {
	case modeHongguo:
		p.accent = hongguoAccent
	case modeBili:
		p.accent = biliAccent
	case modeNetease:
		p.accent = neteaseAccent
	case modeFanqie:
		p.accent = fanqieAccent
	case modeWeread:
		p.accent = wereadAccent
	default:
		p.accent = douyinAccent
	}
	return p
}

// isDark reports whether the window is dark: as chosen, or as the system is.
func (a *app) isDark() bool {
	switch a.theme {
	case "dark":
		return true
	case "light":
		return false
	default:
		if a.win == nil {
			return false
		}
		return mygo.Theme.IsDark()
	}
}

// applyThemeSource has the native parts (menus, scroll bars) follow the choice.
func (a *app) applyThemeSource() {
	if a.win == nil {
		return
	}
	switch a.theme {
	case "dark":
		mygo.Theme.SetSource(mygo.ThemeDark)
	case "light":
		mygo.Theme.SetSource(mygo.ThemeLight)
	default:
		mygo.Theme.SetSource(mygo.ThemeSystem)
	}
}

var themeChoices = []struct{ key, label string }{
	{"", "跟随系统"},
	{"light", "浅色"},
	{"dark", "深色"},
}

func normalizeTheme(v string) string {
	switch v {
	case "light", "dark":
		return v
	default:
		return ""
	}
}

func (a *app) themeIsDark(v string) bool {
	switch normalizeTheme(v) {
	case "dark":
		return true
	case "light":
		return false
	default:
		if a.win == nil {
			return false
		}
		return mygo.Theme.IsDark()
	}
}

func (a *app) setTheme(v string) {
	a.themeFx.reset()
	a.theme = normalizeTheme(v)
	a.applyThemeSource()
}

const (
	themeRevealDuration = 480 * time.Millisecond
	themeRevealFeather  = 20.0
)

type themeTransition struct {
	// capturePending asks the current frame's root to snapshot itself into a
	// GPU canvas before switching to target on the very next frame.
	capturePending bool
	captured       bool
	target         string
	pendingOrigin  ui.Point
	nextSnap       *ui.Canvas

	// Active radial reveal state: snap holds the previous appearance while the
	// live UI underneath renders the new theme.
	revealing bool
	toDark    bool
	origin    ui.Point
	snap      *ui.Canvas
	startedAt time.Time
}

func (fx *themeTransition) reset() {
	*fx = themeTransition{}
}

func (fx *themeTransition) EffectMargin() ui.Point { return ui.Point{} }

func (fx *themeTransition) PaintEffect(p *ui.Painter, box ui.Rect, content *ui.Bitmap, _ ui.Point) {
	if fx.capturePending && !fx.captured && content != nil {
		bw, bh := content.Size()
		if bw > 0 && bh > 0 {
			snap := ui.NewCanvas(bw, bh)
			full := ui.Rect{W: float32(bw), H: float32(bh)}
			snap.Draw(p, func(cp *ui.Painter) {
				cp.ImageRegion(content, full, full, ui.ImageOptions{})
			})
			fx.nextSnap = snap
			fx.captured = true
		}
	}
	if content != nil {
		bw, bh := content.Size()
		p.ImageRegion(content, ui.Rect{W: float32(bw), H: float32(bh)}, box, ui.ImageOptions{})
	}
}

func themeRevealEase(t float32) float32 {
	if t <= 0 {
		return 0
	}
	if t >= 1 {
		return 1
	}
	// Smooth out-power curve: combined with circular area (pi*r^2), the
	// revealed area expands immediately from the control and settles gently.
	return float32(1 - math.Pow(float64(1-t), 2.4))
}

func maxCornerDist(ox, oy, w, h float32) float32 {
	dx := max(ox, w-ox)
	dy := max(oy, h-oy)
	return float32(math.Hypot(float64(dx), float64(dy)))
}

func clampF32(v, lo, hi float32) float32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func (a *app) toggleTheme() {
	a.setTheme(onOff(a.isDark(), "light", "dark"))
}

// setThemeAt changes the appearance to v ("", "light", or "dark"), running a
// circular radial reveal outward from origin whenever the effective light/dark
// appearance flips and ReducedMotion is not requested.
func (a *app) setThemeAt(c *ui.Context, v string, origin ui.Point) {
	next := normalizeTheme(v)
	if a.themeIsDark(next) == a.isDark() || c == nil || c.Preferences().ReduceMotion {
		a.setTheme(next)
		return
	}
	a.themeFx.capturePending = true
	a.themeFx.captured = false
	a.themeFx.target = next
	a.themeFx.pendingOrigin = origin
	a.themeFx.nextSnap = nil
	c.AnimationFrame()
}

// toggleThemeAt switches between light and dark themes with a circular radial
// reveal expanding outward from origin. Falls back to an immediate switch when
// ReducedMotion is requested.
func (a *app) toggleThemeAt(c *ui.Context, origin ui.Point) {
	a.setThemeAt(c, onOff(a.isDark(), "light", "dark"), origin)
}

// advanceThemeTransition commits a pending theme change on the frame right
// after the previous appearance was captured into a GPU canvas.
func (a *app) advanceThemeTransition(c *ui.Context) {
	fx := &a.themeFx
	if !fx.capturePending || !fx.captured {
		return
	}
	a.theme = fx.target
	a.applyThemeSource()

	fx.capturePending = false
	fx.captured = false
	fx.toDark = a.isDark()
	fx.origin = fx.pendingOrigin
	fx.snap = fx.nextSnap
	fx.nextSnap = nil
	fx.startedAt = c.Now()
	fx.revealing = fx.snap != nil
	if fx.revealing {
		c.AnimationFrame()
	}
}

// finishThemeTransitionForTray settles any in-flight theme transition and frees
// its snapshot canvas when the window hibernates into the tray.
func (a *app) finishThemeTransitionForTray() {
	if a.themeFx.capturePending {
		a.theme = a.themeFx.target
		a.applyThemeSource()
	}
	a.themeFx.reset()
}

// themeTransitionOverlay paints the frozen previous theme over the live new
// theme and wipes it away with a soft-edged circular mask expanding from the
// trigger origin.
func (a *app) themeTransitionOverlay(c *ui.Context) {
	fx := &a.themeFx
	if !fx.revealing || fx.snap == nil {
		return
	}
	w, h := c.Size()
	if w <= 0 || h <= 0 {
		fx.revealing = false
		fx.snap = nil
		return
	}
	elapsed := c.Now().Sub(fx.startedAt)
	raw := float32(elapsed) / float32(themeRevealDuration)
	if raw >= 1 {
		fx.revealing = false
		fx.snap = nil
		return
	}
	if raw < 0 {
		raw = 0
	}

	ox, oy := fx.origin.X, fx.origin.Y
	if ox <= 0 && oy <= 0 {
		ox, oy = max(w-120, w*0.5), min(float32(27), h*0.5)
	}
	ox = clampF32(ox, 0, w)
	oy = clampF32(oy, 0, h)

	eased := themeRevealEase(raw)
	maxDist := maxCornerDist(ox, oy, w, h)
	r := eased * (maxDist + themeRevealFeather + 8)
	feather := min(float32(themeRevealFeather), max(float32(4), r*0.28+4))
	outerR := max(r+feather, 1)
	innerAt := clampF32(r/outerR, 0, 0.996)
	cx := clampF32(ox/w, 0.0001, 0.9999)
	cy := clampF32(oy/h, 0.0001, 0.9999)

	snap := fx.snap
	ui.Box(c.Key("theme-transition-old")).
		Absolute().Top(0).Left(0).Right(0).Bottom(0).
		ZIndex(950).
		PassThrough().
		MaskRadialGradient(ui.RadialGradient{
			Center: ui.Point{X: cx, Y: cy},
			Radius: outerR,
			Stops: []ui.GradientStop{
				{Color: ui.Transparent, At: 0},
				{Color: ui.Transparent, At: innerAt},
				{Color: ui.RGB(0, 0, 0), At: 1},
			},
		}).
		Draw(func(p *ui.Painter, box ui.Rect) {
			p.Image(snap.Bitmap(), box, ui.FillBox)
		})

	// Subtle luminous wavefront ring along the expanding edge.
	if r > 2 {
		fade := float32(math.Sin(math.Pi*float64(raw))) * (1 - 0.35*raw)
		if fade > 0.01 {
			ringHalf := min(float32(34), max(float32(10), feather*1.25))
			ringOuter := r + ringHalf
			ringInner := max(float32(0), r-ringHalf)
			inStop := clampF32(ringInner/ringOuter, 0, 0.98)
			midStop := clampF32(r/ringOuter, inStop+0.005, 0.995)
			glow := ui.RGBA(255, 252, 245, 0.20*fade)
			if fx.toDark {
				glow = ui.RGBA(145, 180, 255, 0.15*fade)
			}
			ui.Box(c.Key("theme-transition-ring")).
				Absolute().Top(0).Left(0).Right(0).Bottom(0).
				ZIndex(951).
				PassThrough().
				RadialGradient(ui.RadialGradient{
					Center: ui.Point{X: cx, Y: cy},
					Radius: ringOuter,
					Stops: []ui.GradientStop{
						{Color: ui.Transparent, At: 0},
						{Color: ui.Transparent, At: inStop},
						{Color: glow, At: midStop},
						{Color: ui.Transparent, At: 1},
					},
				})
		}
	}

	c.AnimationFrame()
}
