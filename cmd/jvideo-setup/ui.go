package main

import (
	"bytes"
	_ "embed"
	"fmt"
	"image/png"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"douyin/internal/installer"
)

//go:embed logo.png
var logoPNG []byte

const (
	winWidth  = 560
	winHeight = 648
)

var (
	logoOnce sync.Once
	logoBmp  *ui.Bitmap
)

func appLogo() *ui.Bitmap {
	logoOnce.Do(func() {
		if img, err := png.Decode(bytes.NewReader(logoPNG)); err == nil {
			logoBmp = ui.NewBitmap(img)
		}
	})
	return logoBmp
}

func mustSVG(s string) *ui.SVG { return ui.MustParseSVG([]byte(s)) }

var (
	iconSun         = mustSVG(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="4"/><path d="M12 2v2M12 20v2M4.93 4.93l1.41 1.41M17.66 17.66l1.41 1.41M2 12h2M20 12h2M4.93 19.07l1.41-1.41M17.66 6.34l1.41-1.41"/></svg>`)
	iconMoon        = mustSVG(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M20.985 12.486a9 9 0 1 1-9.473-9.472c.405-.022.617.46.402.803a6 6 0 0 0 8.268 8.268c.344-.215.825-.004.803.401"/></svg>`)
	iconMin         = mustSVG(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"><path d="M5 12h14"/></svg>`)
	iconClose       = mustSVG(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"><path d="M18 6 6 18M6 6l12 12"/></svg>`)
	iconChevronDown = mustSVG(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m6 9 6 6 6-6"/></svg>`)
	iconFolder      = mustSVG(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M20 20a2 2 0 0 0 2-2V8a2 2 0 0 0-2-2h-7.9a2 2 0 0 1-1.69-.9L9.6 3.9A2 2 0 0 0 7.93 3H4a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2Z"/></svg>`)
	iconCheck       = mustSVG(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5" stroke-linecap="round" stroke-linejoin="round"><path d="M20 6 9 17l-5-5"/></svg>`)
	iconAlert       = mustSVG(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="10"/><line x1="12" y1="8" x2="12" y2="12"/><line x1="12" y1="16" x2="12.01" y2="16"/></svg>`)
	iconTrash       = mustSVG(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M3 6h18M19 6v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V6m3 0V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2"/></svg>`)
	iconSparkle     = mustSVG(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="m12 3-1.9 5.8a2 2 0 0 1-1.3 1.3L3 12l5.8 1.9a2 2 0 0 1 1.3 1.3L12 21l1.9-5.8a2 2 0 0 1 1.3-1.3L21 12l-5.8-1.9a2 2 0 0 1-1.3-1.3Z"/></svg>`)
)

type platformTag struct {
	id      string
	name    string
	summary string
	color   ui.Color
}

var jvideoPlatforms = []platformTag{
	{id: installer.FeatureDouyin, name: "抖音", summary: "短视频、直播与弹幕", color: ui.Hex("#fe2c55")},
	{id: installer.FeatureHongguo, name: "红果短剧", summary: "免费短剧与漫剧追剧", color: ui.Hex("#ff4d3d")},
	{id: installer.FeatureBili, name: "哔哩哔哩", summary: "视频、番剧与直播", color: ui.Hex("#fb7299")},
	{id: installer.FeatureNetease, name: "网易云音乐", summary: "歌单、排行与双语歌词", color: ui.Hex("#ec4141")},
	{id: installer.FeatureFanqie, name: "番茄小说", summary: "免费小说、书架与听书", color: ui.Hex("#fa541c")},
	{id: installer.FeatureWeread, name: "微信读书", summary: "书架、榜单与进度同步", color: ui.Hex("#1b88ee")},
}

type setupPalette struct {
	dark          bool
	bgHex         string
	bg            ui.Color
	card          ui.Color
	cardAlt       ui.Color
	chipBg        ui.Color
	popover       ui.Color
	border        ui.Color
	cardHighlight ui.Color
	inputBg       ui.Color
	inputBorder   ui.Color
	inputFocus    ui.Color
	text          ui.Color
	strong        ui.Color
	muted         ui.Color
	faint         ui.Color
	hover         ui.Color
	press         ui.Color
	accent        ui.Color
	accentLight   ui.Color
	accentDeep    ui.Color
	accentHover   ui.Color
	accentSoft    ui.Color
	danger        ui.Color
	dangerLight   ui.Color
	dangerDeep    ui.Color
	dangerHover   ui.Color
	dangerSoft    ui.Color
	success       ui.Color
	successSoft   ui.Color
	warning       ui.Color
	warningSoft   ui.Color
	shadow        ui.Color
	accentShadow  ui.Color
	orbSecondary  ui.Color
}

var (
	white   = ui.RGB(255, 255, 255)
	darkPal = setupPalette{
		dark:          true,
		bgHex:         "#090b10",
		bg:            ui.Hex("#090b10"),
		card:          ui.RGBA(20, 23, 33, 0.90),
		cardAlt:       ui.RGBA(255, 255, 255, 0.04),
		chipBg:        ui.RGBA(255, 255, 255, 0.055),
		popover:       ui.Hex("#1a1d28"),
		border:        ui.RGBA(255, 255, 255, 0.09),
		cardHighlight: ui.RGBA(255, 255, 255, 0.06),
		inputBg:       ui.Hex("#0d0f16"),
		inputBorder:   ui.RGBA(255, 255, 255, 0.13),
		inputFocus:    ui.RGBA(254, 44, 85, 0.72),
		text:          ui.RGBA(255, 255, 255, 0.92),
		strong:        white,
		muted:         ui.RGBA(255, 255, 255, 0.60),
		faint:         ui.RGBA(255, 255, 255, 0.38),
		hover:         ui.RGBA(255, 255, 255, 0.075),
		press:         ui.RGBA(255, 255, 255, 0.13),
		accent:        ui.Hex("#fe2c55"),
		accentLight:   ui.Hex("#ff466c"),
		accentDeep:    ui.Hex("#e01c44"),
		accentHover:   ui.Hex("#ff476c"),
		accentSoft:    ui.RGBA(254, 44, 85, 0.15),
		danger:        ui.Hex("#ef4444"),
		dangerLight:   ui.Hex("#f85c5c"),
		dangerDeep:    ui.Hex("#dc2626"),
		dangerHover:   ui.Hex("#f87171"),
		dangerSoft:    ui.RGBA(239, 68, 68, 0.15),
		success:       ui.Hex("#22c55e"),
		successSoft:   ui.RGBA(34, 197, 94, 0.16),
		warning:       ui.Hex("#f59e0b"),
		warningSoft:   ui.RGBA(245, 158, 11, 0.16),
		shadow:        ui.RGBA(0, 0, 0, 0.62),
		accentShadow:  ui.RGBA(254, 44, 85, 0.36),
		orbSecondary:  ui.Hex("#6366f1"),
	}
	lightPal = setupPalette{
		dark:          false,
		bgHex:         "#f3f5fa",
		bg:            ui.Hex("#f3f5fa"),
		card:          ui.RGBA(255, 255, 255, 0.94),
		cardAlt:       ui.Hex("#f6f8fc"),
		chipBg:        ui.RGBA(255, 255, 255, 0.82),
		popover:       ui.Hex("#ffffff"),
		border:        ui.RGBA(15, 23, 42, 0.085),
		cardHighlight: ui.RGBA(255, 255, 255, 0.95),
		inputBg:       ui.Hex("#f8fafc"),
		inputBorder:   ui.RGBA(15, 23, 42, 0.12),
		inputFocus:    ui.RGBA(254, 44, 85, 0.62),
		text:          ui.RGBA(17, 20, 30, 0.92),
		strong:        ui.Hex("#10131d"),
		muted:         ui.RGBA(17, 20, 30, 0.58),
		faint:         ui.RGBA(17, 20, 30, 0.40),
		hover:         ui.RGBA(15, 23, 42, 0.055),
		press:         ui.RGBA(15, 23, 42, 0.095),
		accent:        ui.Hex("#fe2c55"),
		accentLight:   ui.Hex("#ff456b"),
		accentDeep:    ui.Hex("#e11d48"),
		accentHover:   ui.Hex("#ff3d65"),
		accentSoft:    ui.RGBA(254, 44, 85, 0.10),
		danger:        ui.Hex("#dc2626"),
		dangerLight:   ui.Hex("#ef4444"),
		dangerDeep:    ui.Hex("#b91c1c"),
		dangerHover:   ui.Hex("#ef4444"),
		dangerSoft:    ui.RGBA(220, 38, 38, 0.10),
		success:       ui.Hex("#16a34a"),
		successSoft:   ui.RGBA(22, 163, 74, 0.12),
		warning:       ui.Hex("#d97706"),
		warningSoft:   ui.RGBA(217, 119, 6, 0.12),
		shadow:        ui.RGBA(15, 23, 42, 0.11),
		accentShadow:  ui.RGBA(254, 44, 85, 0.28),
		orbSecondary:  ui.Hex("#818cf8"),
	}
)

var (
	screenAnim = ui.Animation{Spring: ui.SpringOptions{Duration: 360 * time.Millisecond, Bounce: 0.14}}
	panelAnim  = ui.Animation{Spring: ui.SpringOptions{Duration: 300 * time.Millisecond, Bounce: 0.12}}
	microAnim  = ui.Animation{Spring: ui.SpringOptions{Duration: 220 * time.Millisecond, Bounce: 0.16}}
	colorAnim  = ui.Animation{Duration: 180 * time.Millisecond, Oklab: true}
)

func paletteFor(dark bool) setupPalette {
	if dark {
		return darkPal
	}
	return lightPal
}

func (s *setupApp) view(c *ui.Context) {
	if !s.themePicked && s.win != nil {
		s.dark = mygo.Theme.IsDark()
	}
	pal := paletteFor(s.dark)
	if s.win != nil && s.winBg != pal.bgHex {
		s.winBg = pal.bgHex
		s.win.SetBackgroundColor(pal.bgHex)
	}

	var t ui.Theme
	if pal.dark {
		t = *ui.DarkTheme()
		t.Surface = ui.Hex("#202432")
		t.SurfaceHover = ui.Hex("#2b3042")
		t.SurfacePressed = ui.Hex("#343a4f")
	} else {
		t = *ui.LightTheme()
		t.Surface = ui.Hex("#eef1f7")
		t.SurfaceHover = ui.Hex("#e4e8f1")
		t.SurfacePressed = ui.Hex("#d8deeb")
	}
	t.Background = pal.popover
	t.Border = pal.border
	t.Text = pal.text
	t.TextMuted = pal.muted
	t.Accent = pal.accent
	t.AccentHover = pal.accentHover
	t.AccentText = white
	t.Selection = pal.accent.Alpha(0.32)
	t.Radius = 8
	t.Spacing = 4
	t.FontSize = 13
	t.Font = appFont
	c.SetTheme(&t)
	c.SetMenuPresentation(ui.PopoverMenus)

	s.mu.Lock()
	screen := s.screen
	prog := s.progress
	errMsg := s.errMsg
	s.mu.Unlock()

	if !s.screenSeen || s.lastScreen != screen {
		s.screenSeen = true
		s.lastScreen = screen
		s.screenEnteredAt = c.Now()
	}
	enteredAt := s.screenEnteredAt

	root := ui.Box(c.Key("setup-root")).Fill().Background(pal.bg)
	bgColor := root.AnimateColor("root-bg", pal.bg, colorAnim)
	root.Background(bgColor).Draw(func(p *ui.Painter, r ui.Rect) {
		drawAuroraBackdrop(p, r, pal, screen)
	})

	root.Children(func() {
		ui.Column(c.Key("frame")).Fill().Children(func() {
			s.titleBar(c, pal, screen)
			body := ui.Column(c.Key("body")).Grow(1).Padding(4, 28, 18, 28).Justify(ui.Center)
			body.Children(func() {
				stage := ui.Column(c.Key(screenKey(screen))).Gap(12).
					Transition(ui.ElementTransition{
						Animation: &screenAnim,
						Enter:     &ui.Motion{Y: 14, Opacity: 0, Scale: 0.975},
					})
				stage.Children(func() {
					switch screen {
					case screenInstallReady:
						s.installReadyView(c, pal)
					case screenConfirmClose:
						s.confirmCloseView(c, pal)
					case screenInstalling:
						s.progressView(c, pal, "正在安装 Jvideo", prog, false)
					case screenInstallDone:
						s.installDoneView(c, pal, enteredAt)
					case screenUninstallReady:
						s.uninstallReadyView(c, pal)
					case screenUninstalling:
						s.progressView(c, pal, "正在卸载 Jvideo", prog, true)
					case screenUninstallDone:
						s.uninstallDoneView(c, pal, enteredAt)
					case screenError:
						s.errorView(c, pal, errMsg)
					}
				})
			})
		})
	})
}

func screenKey(screen setupScreen) string {
	switch screen {
	case screenInstallReady:
		return "screen-install-ready"
	case screenConfirmClose:
		return "screen-confirm-close"
	case screenInstalling:
		return "screen-installing"
	case screenInstallDone:
		return "screen-install-done"
	case screenUninstallReady:
		return "screen-uninstall-ready"
	case screenUninstalling:
		return "screen-uninstalling"
	case screenUninstallDone:
		return "screen-uninstall-done"
	default:
		return "screen-error"
	}
}

// drawAuroraBackdrop paints a living, subtle two-orb ambient aurora directly on
// the root element, guaranteeing it always sits behind every foreground control.
func drawAuroraBackdrop(p *ui.Painter, r ui.Rect, pal setupPalette, screen setupScreen) {
	phase := 0.0
	if !p.Preferences().ReduceMotion {
		// Smooth, low-overhead ambient drift (30fps partial repaint only).
		phase = float64(p.Now().UnixMilli()%18000) / 18000.0 * 2 * math.Pi
		p.AnimationFrameRate(30)
	}

	primary := pal.accent
	switch screen {
	case screenInstallDone, screenUninstallDone:
		primary = pal.success
	case screenConfirmClose:
		primary = pal.warning
	case screenError:
		primary = pal.danger
	}

	pAlpha, sAlpha := float32(0.11), float32(0.075)
	if pal.dark {
		pAlpha, sAlpha = 0.17, 0.11
	}

	// Primary orb softly drifts near the top-center hero.
	cx1 := float32(0.46 + 0.09*math.Sin(phase))
	cy1 := float32(0.15 + 0.05*math.Cos(phase*0.8))
	rad1 := r.W * float32(0.68+0.05*math.Sin(phase*1.3))
	p.FillRadialGradient(r, ui.RadialGradient{
		Center: ui.Point{X: cx1, Y: cy1},
		Radius: rad1,
		Oklab:  true,
		Stops: []ui.GradientStop{
			{Color: primary.Alpha(pAlpha), At: 0},
			{Color: primary.Alpha(pAlpha * 0.36), At: 0.48},
			{Color: ui.Transparent, At: 1},
		},
	}, 0)

	// Secondary orb floats gently on the opposite diagonal for depth.
	cx2 := float32(0.82 + 0.08*math.Cos(phase*0.9+1.1))
	cy2 := float32(0.76 + 0.07*math.Sin(phase*0.7+0.6))
	rad2 := r.W * 0.62
	p.FillRadialGradient(r, ui.RadialGradient{
		Center: ui.Point{X: cx2, Y: cy2},
		Radius: rad2,
		Oklab:  true,
		Stops: []ui.GradientStop{
			{Color: pal.orbSecondary.Alpha(sAlpha), At: 0},
			{Color: pal.orbSecondary.Alpha(sAlpha * 0.30), At: 0.52},
			{Color: ui.Transparent, At: 1},
		},
	}, 0)
}

func (s *setupApp) titleBar(c *ui.Context, pal setupPalette, screen setupScreen) {
	busy := screen == screenInstalling || screen == screenUninstalling
	bar := ui.Row(c.Key("titlebar")).Height(44).Padding(0, 14, 0, 18).AlignItems(ui.Center).Gap(8)
	bar.Children(func() {
		// Drag zone covers the left title area.
		drag := ui.Row(c.Key("drag-zone")).Grow(1).Height(44).AlignItems(ui.Center).Gap(8).DragWindow()
		drag.Children(func() {
			dotColor := pal.accent
			if screen == screenInstallDone || screen == screenUninstallDone {
				dotColor = pal.success
			} else if screen == screenError {
				dotColor = pal.danger
			}
			ui.Box(c.Key("title-dot")).Size(7, 7).Radius(999).Background(dotColor).Shrink(0)
			label := "Jvideo 安装向导"
			if s.uninstallMode {
				label = "Jvideo 卸载向导"
			}
			ui.Text(c, label).FontSize(12).FontWeight(500).TextColor(pal.muted).SingleLine()
		})

		// Theme toggle button with subtle spin feedback.
		themeIcon := iconSun
		themeTip := "切换到浅色主题"
		if !pal.dark {
			themeIcon = iconMoon
			themeTip = "切换到深色主题"
		}
		if winIconButton(c, "theme-toggle", themeIcon, pal, false, themeTip, true).Clicked() {
			s.dark = !s.dark
			s.themePicked = true
		}

		// Minimize button.
		if winIconButton(c, "win-min", iconMin, pal, false, "最小化", false).Clicked() && s.win != nil {
			s.win.Minimize()
		}

		// Close button (disabled during active file writes).
		closeBtn := winIconButton(c, "win-close", iconClose, pal, true, "关闭", false)
		if busy {
			closeBtn.Disabled(true).Opacity(0.35)
		} else if closeBtn.Clicked() {
			s.quit()
		}
	})
}

func winIconButton(c *ui.Context, key string, ic *ui.SVG, pal setupPalette, dangerHover bool, label string, spinOnHover bool) ui.Element {
	b := ui.ButtonBase(c.Key(key)).Size(28, 28).Center().Radius(8).Label(label).FocusRing(false)
	bg := ui.Transparent
	fg := pal.muted
	scaleTarget := float32(1)
	if b.Pressed() {
		scaleTarget = 0.92
	} else if b.Hovered() {
		scaleTarget = 1.04
	}
	if b.Hovered() {
		if dangerHover {
			bg = pal.danger
			fg = white
		} else {
			bg = pal.hover
			fg = pal.strong
		}
	}
	sc := b.AnimateTo("sc", scaleTarget, microAnim)
	b.Background(b.AnimateColor("bg", bg, colorAnim)).Scale(sc, sc)
	return b.Children(func() {
		icon := ui.Icon(c, ic).Size(14, 14).TextColor(fg)
		if spinOnHover {
			rotTarget := float32(0)
			if b.Hovered() {
				rotTarget = 22
			}
			icon.Rotate(b.AnimateTo("rot", rotTarget, microAnim))
		}
	}).Tooltip(label)
}

func (s *setupApp) heroHeader(c *ui.Context, pal setupPalette, title, subtitle string, showPlatforms bool) {
	ui.Row(c.Key("hero")).AlignItems(ui.Center).Gap(16).Children(func() {
		// Breathing brand emblem without double-clipping the squircle icon.
		emblem := ui.Box(c.Key("logo-box")).Size(68, 68).Center().Shrink(0)
		emblem.Draw(func(p *ui.Painter, r ui.Rect) {
			pulse := float32(0.5)
			if !p.Preferences().ReduceMotion {
				t := float64(p.Now().UnixMilli()%3600) / 3600.0 * 2 * math.Pi
				pulse = float32(0.5 + 0.5*math.Sin(t))
				p.AnimationFrameRate(30)
			}
			glowA := float32(0.14 + 0.08*pulse)
			if pal.dark {
				glowA = float32(0.24 + 0.10*pulse)
			}
			halo := ui.Rect{X: r.X - 10, Y: r.Y - 10, W: r.W + 20, H: r.H + 20}
			p.FillRadialGradient(halo, ui.RadialGradient{
				Center: ui.Point{X: 0.5, Y: 0.5},
				Radius: (r.W + 20) * 0.5,
				Oklab:  true,
				Stops: []ui.GradientStop{
					{Color: pal.accent.Alpha(glowA), At: 0},
					{Color: pal.accent.Alpha(glowA * 0.25), At: 0.62},
					{Color: ui.Transparent, At: 1},
				},
			}, 0)
		})
		emblem.Children(func() {
			if bmp := appLogo(); bmp != nil {
				ui.Image(c, bmp).Size(64, 64).Fit(ui.Contain)
			}
		})

		ui.Column(c.Key("hero-text")).Grow(1).MinWidth(0).Gap(6).Children(func() {
			ui.Row(c.Key("hero-title-row")).AlignItems(ui.Center).Gap(9).Children(func() {
				ui.Text(c, title).FontSize(24).FontWeight(700).TextColor(pal.strong).SingleLine()
				if s.version != "" {
					ui.Box(c.Key("ver-pill")).Padding(2, 9).Radius(999).
						Background(pal.accentSoft).Border(1, pal.accent.Alpha(0.22)).Children(func() {
						ui.Text(c, "v"+s.version).FontSize(11.5).FontWeight(600).TextColor(pal.accent).SingleLine()
					})
				}
			})
			if showPlatforms {
				ui.Row(c.Key("platform-chips")).Gap(6).AlignItems(ui.Center).Children(func() {
					for _, tag := range jvideoPlatforms {
						ui.Row(c.Key("plat-"+tag.name)).Padding(3, 8).Radius(999).Gap(5).AlignItems(ui.Center).
							Background(pal.chipBg).Border(1, pal.border).Children(func() {
							ui.Box(c.Key("dot-"+tag.name)).Size(6, 6).Radius(999).Background(tag.color).Shrink(0)
							ui.Text(c, tag.name).FontSize(11).FontWeight(500).TextColor(pal.muted).SingleLine()
						})
					}
				})
			} else {
				ui.Text(c, subtitle).FontSize(12.5).TextColor(pal.muted).SingleLine()
			}
		})
	})
}

func surfaceCard(c *ui.Context, key string, pal setupPalette, pad, gap float32) ui.Element {
	return ui.Column(c.Key(key)).Padding(pad).Gap(gap).Radius(18).
		Background(pal.card).Border(1, pal.border).
		InsetShadow(0, 1, 0, 0, pal.cardHighlight).
		Shadow(0, 14, 34, -8, pal.shadow)
}

func (s *setupApp) installReadyView(c *ui.Context, pal setupPalette) {
	s.refreshDiskSpace()
	s.heroHeader(c, pal, "Jvideo", "原生桌面影音客户端 · 按需选择功能，安装后可随时增减", false)

	if s.existing.Found {
		msg := "检测到本机已安装 Jvideo，将自动保留配置并覆盖升级"
		if s.existing.Version != "" {
			msg = fmt.Sprintf("检测到已安装 Jvideo v%s，将自动保留配置并升级", s.existing.Version)
		}
		ui.Row(c.Key("upgrade-banner")).Padding(9, 12).Radius(11).Gap(8).AlignItems(ui.Center).
			Background(pal.accentSoft).Border(1, pal.accent.Alpha(0.24)).Children(func() {
			ui.Icon(c, iconSparkle).Size(14, 14).TextColor(pal.accent).Shrink(0)
			ui.Text(c, msg).FontSize(12).TextColor(pal.text).Grow(1).Shrink(1).MinWidth(0).SingleLine()
		})
	}

	// Main action card.
	card := surfaceCard(c, "install-card", pal, 15, 10)
	card.Children(func() {
		s.featurePicker(c, pal)
		s.resourcePreflight(c, pal)

		ctaLabel := "立即安装"
		if s.existing.Found {
			ctaLabel = "立即升级"
		}
		cta := primaryButton(c, "start-install", ctaLabel, pal.accent, pal.accentLight, pal.accentDeep, pal.accentHover, pal.accentShadow, true)
		if cta.Clicked() {
			s.startInstall(false)
		}

		// Expandable custom options header with smoothly rotating chevron.
		toggle := ui.ButtonBase(c.Key("toggle-custom")).Height(34).Padding(0, 8).Radius(9).
			AlignItems(ui.Center).Justify(ui.SpaceBetween).FocusRing(false).Label("自定义安装选项")
		toggleBg := ui.Transparent
		if toggle.Hovered() {
			toggleBg = pal.hover
		}
		toggle.Background(toggle.AnimateColor("bg", toggleBg, colorAnim))
		toggle.Children(func() {
			ui.Row(c.Key("custom-left")).AlignItems(ui.Center).Gap(7).Grow(1).MinWidth(0).Children(func() {
				ui.Icon(c, iconFolder).Size(14, 14).TextColor(pal.muted).Shrink(0)
				ui.Text(c, "自定义安装选项").FontSize(12.5).FontWeight(500).TextColor(pal.text).SingleLine()
				if !s.customOpen {
					ui.Text(c, "· "+s.installDir).FontSize(11.5).TextColor(pal.faint).Grow(1).Shrink(1).MinWidth(0).SingleLine()
				}
			})
			chevAngle := float32(0)
			if s.customOpen {
				chevAngle = 180
			}
			rot := toggle.AnimateTo("chev-rot", chevAngle, panelAnim)
			ui.Icon(c, iconChevronDown).Size(14, 14).TextColor(pal.muted).Shrink(0).Rotate(rot)
		})
		if toggle.Clicked() {
			s.customOpen = !s.customOpen
		}

		if s.customOpen {
			panel := ui.Column(c.Key("custom-panel")).Gap(12).
				Transition(ui.ElementTransition{
					Animation: &panelAnim,
					Enter:     &ui.Motion{Collapse: true, Y: -6, Opacity: 0},
					Exit:      &ui.Motion{Collapse: true, Y: -6, Opacity: 0},
				})
			panel.Children(func() {
				ui.Box(c.Key("custom-sep")).Height(1).Background(pal.border)

				// Directory picker row.
				ui.Column(c.Key("dir-section")).Gap(6).Children(func() {
					ui.Row(c.Key("dir-row")).Gap(8).AlignItems(ui.Center).Children(func() {
						focused := c.Focused(s.dirInput)
						bd := pal.inputBorder
						if focused {
							bd = pal.inputFocus
						}
						box := ui.Row(c.Key("dir-input-box")).Grow(1).Height(34).Padding(0, 10).Radius(9).
							AlignItems(ui.Center).Background(pal.inputBg).Border(1, bd)
						box.Children(func() {
							in := ui.TextInputBase(c.Key("install-dir-input"), &s.installDir).Bind(&s.dirInput).
								Grow(1).MinWidth(0).FontSize(12.5).TextColor(pal.text).Placeholder("输入或选择安装目录").
								PlaceholderColor(pal.faint).Label("安装目录")
							if in.Changed() {
								s.refreshDiskSpace()
							}
						})
						if secondaryButton(c, "browse-dir", "浏览…", pal).Height(34).Padding(0, 14).Clicked() {
							s.browseDir()
						}
					})

					// Disk space summary.
					var parts []string
					if s.bundle != nil && s.bundle.Meta.InstalledSize > 0 {
						parts = append(parts, "预计占用 "+installer.FormatBytes(uint64(s.bundle.Meta.InstalledSize)))
					}
					if s.freeBytesOK {
						parts = append(parts, "目标磁盘可用 "+installer.FormatBytes(s.freeBytes))
					}
					if len(parts) > 0 {
						ui.Text(c, strings.Join(parts, "  ·  ")).FontSize(11.5).TextColor(pal.faint).SingleLine()
					}
				})

				// Option checkboxes row.
				ui.Row(c.Key("options-row")).Gap(18).AlignItems(ui.Center).Children(func() {
					optionCheck(c, "opt-desktop", "创建桌面快捷方式", &s.desktopShortcut, pal)
					optionCheck(c, "opt-startmenu", "开始菜单快捷方式", &s.startMenuShortcut, pal)
				})
			})
		}
	})

	// Footer hint.
	ui.Row(c.Key("footer-hint")).Justify(ui.SpaceBetween).AlignItems(ui.Center).Padding(0, 4).Children(func() {
		ui.Text(c, "仅安装到当前用户目录，无需管理员权限").FontSize(11.5).TextColor(pal.faint).SingleLine()
		ui.Text(c, "安装后可在「设置 → 功能模块」随时增减").FontSize(11.5).TextColor(pal.faint).SingleLine()
	})
}

func (s *setupApp) featurePicker(c *ui.Context, pal setupPalette) {
	selected := s.selectedFeatures()
	ui.Column(c.Key("feature-picker")).Gap(6).Children(func() {
		ui.Row(c.Key("feature-picker-head")).AlignItems(ui.Center).Justify(ui.SpaceBetween).Padding(0, 2).Children(func() {
			ui.Text(c, "选择要安装的功能").FontSize(12.5).FontWeight(600).TextColor(pal.strong).SingleLine()
			if s.featureHint != "" {
				ui.Text(c, s.featureHint).FontSize(11.5).FontWeight(500).TextColor(pal.warning).SingleLine()
			} else {
				ui.Text(c, fmt.Sprintf("已选 %d/%d 项 · 后续可随时增减", len(selected), len(jvideoPlatforms))).
					FontSize(11.5).TextColor(pal.faint).SingleLine()
			}
		})

		for rowIdx := 0; rowIdx < len(jvideoPlatforms); rowIdx += 2 {
			ui.Row(c.Key(fmt.Sprintf("feat-row-%d", rowIdx))).Gap(8).Children(func() {
				for _, tag := range jvideoPlatforms[rowIdx:min(rowIdx+2, len(jvideoPlatforms))] {
					tag := tag
					on := s.enabledFeatures[tag.id]
					tile := ui.ButtonBase(c.Key("feat-"+tag.id)).Role(ui.RoleCheckBox).Checked(on).Label(tag.name).
						Grow(1).MinWidth(0).Height(44).Padding(0, 11).Radius(11).AlignItems(ui.Center).Gap(9).FocusRing(false)

					bg := pal.cardAlt
					bd := pal.border
					if on {
						bg = tag.color.Alpha(0.10)
						if !pal.dark {
							bg = tag.color.Alpha(0.07)
						}
						bd = tag.color.Alpha(0.38)
					}
					if tile.Hovered() {
						if on {
							bg = tag.color.Alpha(0.15)
						} else {
							bg = pal.hover
						}
					}
					tile.Background(tile.AnimateColor("bg", bg, colorAnim)).Border(1, tile.AnimateColor("bd", bd, colorAnim))
					tile.Children(func() {
						dotColor := tag.color
						if !on {
							dotColor = pal.faint
						}
						ui.Box(c.Key("feat-dot-"+tag.id)).Size(8, 8).Radius(999).Background(dotColor).Shrink(0)
						ui.Column(c.Key("feat-text-" + tag.id)).Grow(1).MinWidth(0).Gap(1).Children(func() {
							nameCol := pal.muted
							if on {
								nameCol = pal.strong
							}
							ui.Text(c, tag.name).FontSize(12.5).FontWeight(600).TextColor(nameCol).SingleLine()
							ui.Text(c, tag.summary).FontSize(10.5).TextColor(pal.faint).SingleLine()
						})
						chk := ui.Box(c.Key("feat-chk-"+tag.id)).Size(16, 16).Radius(5).Center().Shrink(0)
						chkBg := pal.inputBg
						if on {
							chkBg = tag.color
						}
						chk.Background(chk.AnimateColor("bg", chkBg, colorAnim))
						if on {
							chk.Children(func() {
								ui.Icon(c, iconCheck).Size(11, 11).TextColor(white)
							})
						} else {
							chk.Border(1.2, pal.inputBorder)
						}
					})
					if tile.Clicked() {
						s.toggleFeature(tag.id)
					}
				}
				if rowIdx+1 >= len(jvideoPlatforms) { // an odd one out keeps half the row
					ui.Box(c.Key(fmt.Sprintf("feat-pad-%d", rowIdx))).Grow(1).MinWidth(0)
				}
			})
		}
	})
}

func (s *setupApp) resourcePreflight(c *ui.Context, pal setupPalette) {
	reqs := installer.RequiredResources(s.selectedFeatures())
	if len(reqs) == 0 {
		ui.Row(c.Key("res-none")).Padding(7, 10).Radius(10).Gap(7).AlignItems(ui.Center).
			Background(pal.successSoft).Border(1, pal.success.Alpha(0.22)).Children(func() {
			ui.Icon(c, iconCheck).Size(12, 12).TextColor(pal.success).Shrink(0)
			ui.Text(c, "当前所选功能无需额外系统组件，可直接轻量安装使用").FontSize(11.5).TextColor(pal.success).SingleLine()
		})
		return
	}

	missingCount := 0
	for _, r := range reqs {
		if !s.resourceInstalled[r.ID] {
			missingCount++
		}
	}
	boxBg := pal.cardAlt
	boxBd := pal.border
	if missingCount > 0 {
		boxBg = pal.warningSoft
		boxBd = pal.warning.Alpha(0.28)
	}
	ui.Column(c.Key("res-preflight")).Padding(8, 11).Radius(10).Gap(5).
		Background(boxBg).Border(1, boxBd).Children(func() {
		ui.Row(c.Key("res-preflight-head")).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
			ui.Text(c, "所需运行组件").FontSize(11.5).FontWeight(600).TextColor(pal.text).SingleLine()
			if missingCount == 0 {
				ui.Text(c, "本机已全部就绪").FontSize(11).FontWeight(500).TextColor(pal.success).SingleLine()
			} else {
				ui.Text(c, fmt.Sprintf("缺少 %d 项 · 安装时将自动下载并安装", missingCount)).
					FontSize(11).FontWeight(500).TextColor(pal.warning).SingleLine()
			}
		})
		for _, r := range reqs {
			installed := s.resourceInstalled[r.ID]
			ui.Row(c.Key("res-item-" + r.ID)).Gap(6).AlignItems(ui.Center).Children(func() {
				if installed {
					ui.Icon(c, iconCheck).Size(11, 11).TextColor(pal.success).Shrink(0)
				} else {
					ui.Box(c.Key("res-dot-"+r.ID)).Size(6, 6).Radius(999).Background(pal.warning).Shrink(0)
				}
				ui.Text(c, r.Name).FontSize(11.5).FontWeight(500).TextColor(pal.text).SingleLine()
				ui.Text(c, "· "+r.Reason).FontSize(11).TextColor(pal.muted).Grow(1).Shrink(1).MinWidth(0).SingleLine()
				status := "将自动安装"
				statusCol := pal.warning
				if installed {
					status = "已就绪"
					statusCol = pal.success
				}
				ui.Text(c, status).FontSize(11).FontWeight(600).TextColor(statusCol).SingleLine().Shrink(0)
			})
		}
	})
}

func (s *setupApp) confirmCloseView(c *ui.Context, pal setupPalette) {
	action := "安装"
	if s.uninstallMode {
		action = "卸载"
	}
	card := surfaceCard(c, "confirm-close-card", pal, 24, 16)
	card.Children(func() {
		ui.Row(c.Key("cc-head")).Gap(14).AlignItems(ui.Center).Children(func() {
			ui.Box(c.Key("cc-badge")).Size(46, 46).Radius(13).Center().Background(pal.warningSoft).Shrink(0).Children(func() {
				ui.Icon(c, iconAlert).Size(22, 22).TextColor(pal.warning)
			})
			ui.Column(c.Key("cc-titles")).Gap(3).Grow(1).MinWidth(0).Children(func() {
				ui.Text(c, "检测到 Jvideo 正在运行").FontSize(17).FontWeight(700).TextColor(pal.strong)
				ui.Text(c, fmt.Sprintf("需要关闭正在运行的 Jvideo 后才能继续%s。", action)).FontSize(12.5).TextColor(pal.muted)
			})
		})
		ui.Row(c.Key("cc-actions")).Gap(10).Justify(ui.End).Children(func() {
			if secondaryButton(c, "cc-back", "返回", pal).Height(38).Padding(0, 18).Clicked() {
				if s.uninstallMode {
					s.screen = screenUninstallReady
				} else {
					s.screen = screenInstallReady
				}
			}
			if primaryButton(c, "cc-continue", "关闭 Jvideo 并继续", pal.accent, pal.accentLight, pal.accentDeep, pal.accentHover, pal.accentShadow, false).Height(38).Padding(0, 20).Clicked() {
				if s.uninstallMode {
					s.startUninstall(true)
				} else {
					s.startInstall(true)
				}
			}
		})
	})
}

func (s *setupApp) progressView(c *ui.Context, pal setupPalette, heading string, prog installer.Progress, uninstall bool) {
	frac := prog.Fraction
	if frac < 0 {
		frac = 0
	}
	if frac > 1 {
		frac = 1
	}
	pct := int(math.Round(float64(frac) * 100))

	card := surfaceCard(c, "progress-card", pal, 24, 18)
	card.Children(func() {
		ui.Row(c.Key("prog-head")).AlignItems(ui.Center).Gap(14).Children(func() {
			// App icon surrounded by a smoothly rotating luminous orbital ring.
			orbit := ui.Box(c.Key("prog-logo")).Size(58, 58).Center().Shrink(0)
			orbit.Draw(func(p *ui.Painter, r ui.Rect) {
				angle := float32(0)
				if !p.Preferences().ReduceMotion {
					angle = float32(p.Now().UnixMilli()%1800) / 1800.0 * 360.0
					p.AnimationFrameRate(60)
				}
				cx, cy := r.X+r.W/2, r.Y+r.H/2
				rad := r.W/2 - 2.5

				var track ui.Path
				track.Circle(cx, cy, rad)
				p.StrokePath(&track, 2.2, pal.border)

				var ring ui.Path
				ring.Circle(cx, cy, rad)
				p.StrokePathConicGradient(&ring, 2.6, ui.ConicGradient{
					Angle: angle,
					Oklab: true,
					Stops: []ui.GradientStop{
						{Color: ui.Transparent, At: 0},
						{Color: pal.accent.Alpha(0.18), At: 0.42},
						{Color: pal.accentLight, At: 0.88},
						{Color: white.Alpha(0.95), At: 0.97},
						{Color: ui.Transparent, At: 1},
					},
				})
			})
			orbit.Children(func() {
				if bmp := appLogo(); bmp != nil {
					ui.Image(c, bmp).Size(44, 44).Fit(ui.Contain)
				}
			})

			ui.Column(c.Key("prog-titles")).Grow(1).MinWidth(0).Gap(3).Children(func() {
				ui.Text(c, heading).FontSize(17.5).FontWeight(700).TextColor(pal.strong).SingleLine()
				stage := prog.Stage
				if stage == "" {
					stage = "正在处理…"
				}
				ui.Text(c, stage).FontSize(12.5).TextColor(pal.muted).SingleLine()
			})
			ui.Text(c, fmt.Sprintf("%d%%", pct)).FontSize(23).FontWeight(700).TextColor(pal.accent).SingleLine()
		})

		// Smooth spring-interpolated liquid shimmer progress bar.
		track := ui.Box(c.Key("prog-track")).Height(10).Radius(999).Clip().Background(pal.hover)
		animFrac := track.AnimateTo("frac", frac, ui.Animation{Spring: ui.SpringOptions{Duration: 320 * time.Millisecond}})
		track.Draw(func(p *ui.Painter, r ui.Rect) {
			w := r.W * animFrac
			if w <= 0 {
				return
			}
			if w < r.H {
				w = r.H
			}
			fillRect := ui.Rect{X: r.X, Y: r.Y, W: w, H: r.H}
			p.FillGradient(fillRect, ui.LinearGradient{
				Angle: 90,
				Oklab: true,
				Stops: []ui.GradientStop{
					{Color: pal.accentDeep, At: 0},
					{Color: pal.accent, At: 0.65},
					{Color: pal.accentLight, At: 1},
				},
			}, r.H/2)

			if !p.Preferences().ReduceMotion {
				// Continuous soft highlight gliding along the active bar.
				t := float32(p.Now().UnixMilli()%1500) / 1500.0
				p.AnimationFrameRate(60)
				p.Clip(fillRect, r.H/2, func() {
					shimmerW := max(r.W*0.32, 68)
					sx := r.X - shimmerW + (w+shimmerW*1.6)*t
					p.FillGradient(ui.Rect{X: sx, Y: r.Y, W: shimmerW, H: r.H}, ui.LinearGradient{
						Angle: 90,
						Stops: []ui.GradientStop{
							{Color: ui.Transparent, At: 0},
							{Color: white.Alpha(0.42), At: 0.5},
							{Color: ui.Transparent, At: 1},
						},
					}, 0)
				})
				// Soft luminous bead at the leading tip.
				tipR := ui.Rect{X: r.X + w - r.H + 1, Y: r.Y + 1.5, W: r.H - 3, H: r.H - 3}
				p.Fill(tipR, white.Alpha(0.70), (r.H-3)/2)
			}
		})

		// 3-step live milestone row aligned with installer.Install / Uninstall stages.
		steps := [3]string{"解压应用文件", "快捷方式与配置", "安装所需组件"}
		activeIdx := 0
		if uninstall {
			steps = [3]string{"检查运行状态", "清理快捷方式与注册", "删除应用文件"}
			if frac >= 0.78 {
				activeIdx = 2
			} else if frac >= 0.32 {
				activeIdx = 1
			}
		} else {
			if frac >= 0.84 {
				activeIdx = 2
			} else if frac >= 0.72 {
				activeIdx = 1
			}
		}
		ui.Row(c.Key("prog-steps")).Gap(8).Justify(ui.SpaceBetween).Children(func() {
			for i, label := range steps {
				done := i < activeIdx || frac >= 0.99
				active := i == activeIdx && !done
				chipBg := pal.cardAlt
				chipBd := pal.border
				textCol := pal.faint
				if done {
					chipBg = pal.successSoft
					chipBd = pal.success.Alpha(0.24)
					textCol = pal.success
				} else if active {
					chipBg = pal.accentSoft
					chipBd = pal.accent.Alpha(0.28)
					textCol = pal.accent
				}
				ui.Row(c.Key(fmt.Sprintf("step-%d", i))).Grow(1).Padding(6, 8).Radius(9).Gap(6).
					AlignItems(ui.Center).Justify(ui.Center).Background(chipBg).Border(1, chipBd).Children(func() {
					if done {
						ui.Icon(c, iconCheck).Size(12, 12).TextColor(pal.success).Shrink(0)
					} else {
						dot := ui.Box(c.Key(fmt.Sprintf("step-dot-%d", i))).Size(8, 8).Shrink(0)
						dot.Draw(func(p *ui.Painter, r ui.Rect) {
							cx, cy := r.X+r.W/2, r.Y+r.H/2
							col := pal.faint
							if active {
								col = pal.accent
								if !p.Preferences().ReduceMotion {
									t := float64(p.Now().UnixMilli()%1200) / 1200.0
									p.AnimationFrameRate(30)
									ringR := float32(2.6 + 3.0*t)
									var halo ui.Path
									halo.Circle(cx, cy, ringR)
									p.StrokePath(&halo, 1.2, col.Alpha(float32(1-t)*0.65))
								}
							}
							var core ui.Path
							core.Circle(cx, cy, 2.8)
							p.FillPath(&core, col)
						})
					}
					ui.Text(c, label).FontSize(11).FontWeight(500).TextColor(textCol).SingleLine()
				})
			}
		})

		detail := prog.Detail
		if detail == "" {
			detail = "请稍候，很快就好…"
		}
		ui.Text(c, detail).FontSize(11.5).TextColor(pal.faint).SingleLine()
	})
}

func (s *setupApp) installDoneView(c *ui.Context, pal setupPalette, enteredAt time.Time) {
	dir := s.finalInstallDir
	if dir == "" {
		dir = s.installDir
	}
	card := surfaceCard(c, "done-card", pal, 24, 18)
	card.Children(func() {
		ui.Row(c.Key("done-head")).Gap(16).AlignItems(ui.Center).Children(func() {
			celebrationBadge(c, "done-badge", pal, enteredAt, true)
			ui.Column(c.Key("done-titles")).Gap(4).Grow(1).MinWidth(0).Children(func() {
				ui.Text(c, "Jvideo 安装完成").FontSize(20).FontWeight(700).TextColor(pal.strong)
				ui.Text(c, fmt.Sprintf("已启用 %s。后续可在应用内「设置 → 功能模块」随时新增或调整。", installer.FormatFeatureNames(s.selectedFeatures()))).FontSize(12.5).TextColor(pal.muted)
			})
		})

		ui.Column(c.Key("done-path-box")).Padding(10, 12).Radius(11).Gap(3).
			Background(pal.cardAlt).Border(1, pal.border).Children(func() {
			ui.Text(c, "安装位置").FontSize(11).TextColor(pal.faint)
			ui.Text(c, dir).FontSize(12).TextColor(pal.text).Selectable()
		})

		s.mu.Lock()
		outcomes := append([]installer.ResourceInstallOutcome(nil), s.resourceOutcomes...)
		retrying := s.retryingResources
		s.mu.Unlock()
		if len(outcomes) > 0 {
			var failed []installer.ResourceInstallOutcome
			var readyNames []string
			for _, o := range outcomes {
				if o.Err != "" || !o.Installed {
					failed = append(failed, o)
				} else {
					readyNames = append(readyNames, o.Name)
				}
			}
			if len(failed) == 0 {
				ui.Row(c.Key("done-res-ok")).Padding(8, 11).Radius(10).Gap(7).AlignItems(ui.Center).
					Background(pal.successSoft).Border(1, pal.success.Alpha(0.24)).Children(func() {
					ui.Icon(c, iconCheck).Size(13, 13).TextColor(pal.success).Shrink(0)
					ui.Text(c, "所需运行组件已全部就绪："+strings.Join(readyNames, "、")).
						FontSize(11.5).TextColor(pal.success).Grow(1).Shrink(1).MinWidth(0).SingleLine()
				})
			} else {
				ui.Column(c.Key("done-res-warn")).Padding(10, 12).Radius(10).Gap(6).
					Background(pal.warningSoft).Border(1, pal.warning.Alpha(0.30)).Children(func() {
					ui.Row(c.Key("done-res-warn-head")).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(8).Children(func() {
						ui.Row(c.Key("done-res-warn-title")).Gap(6).AlignItems(ui.Center).Grow(1).MinWidth(0).Children(func() {
							ui.Icon(c, iconAlert).Size(13, 13).TextColor(pal.warning).Shrink(0)
							ui.Text(c, "部分运行组件未能自动安装，可在下方重试或进入「设置 → 功能模块」补装").
								FontSize(11.5).FontWeight(600).TextColor(pal.warning).Grow(1).Shrink(1).MinWidth(0)
						})
						retryLabel := "重试安装组件"
						if retrying {
							retryLabel = "安装中…"
						}
						rb := secondaryButton(c, "done-res-retry", retryLabel, pal).Height(28).Padding(0, 10)
						if retrying {
							rb.Disabled(true).Opacity(0.55)
						} else if rb.Clicked() {
							s.retryResources()
						}
					})
					for _, f := range failed {
						detail := f.Err
						if detail == "" {
							detail = "未检测到已安装"
						}
						ui.Text(c, fmt.Sprintf("· %s：%s", f.Name, detail)).FontSize(11).TextColor(pal.muted)
					}
				})
			}
		}

		ui.Row(c.Key("done-actions")).Gap(10).Children(func() {
			if primaryButton(c, "done-launch", "立即启动 Jvideo", pal.accent, pal.accentLight, pal.accentDeep, pal.accentHover, pal.accentShadow, true).Grow(1).Clicked() {
				s.launchAndQuit()
			}
			if secondaryButton(c, "done-close", "完成", pal).Height(44).Padding(0, 22).Clicked() {
				s.quit()
			}
		})
	})
}

// celebrationBadge draws an animated emerald badge with an expanding ripple,
// self-drawing checkmark path, and tasteful micro-sparkle burst that settles cleanly.
func celebrationBadge(c *ui.Context, key string, pal setupPalette, enteredAt time.Time, drawCheck bool) {
	badge := ui.Box(c.Key(key)).Size(54, 54).Center().Shrink(0)
	badge.Draw(func(p *ui.Painter, r ui.Rect) {
		const totalDur = 1.35
		elapsed := totalDur
		if !p.Preferences().ReduceMotion && !enteredAt.IsZero() {
			sec := p.Now().Sub(enteredAt).Seconds()
			if sec < 0 {
				sec = 0
			}
			elapsed = sec
			if elapsed < totalDur {
				p.AnimationFrameRate(60)
			}
		}

		cx, cy := r.X+r.W/2, r.Y+r.H/2

		// 1. Expanding celebratory ripple ring (0 -> 0.72s).
		if elapsed < 0.72 {
			rt := float32(elapsed / 0.72)
			eased := easeOutCubic(rt)
			var ripple ui.Path
			ripple.Circle(cx, cy, r.W*0.48+20*eased)
			p.StrokePath(&ripple, 2.2*(1-eased)+0.5, pal.success.Alpha((1-eased)*0.55))
		}

		// 2. Micro-sparkle burst radiating cleanly from outside the badge perimeter (0.04 -> 1.25s).
		if elapsed > 0.04 && elapsed < 1.25 {
			st := float32((elapsed - 0.04) / 1.21)
			ease := easeOutCubic(st)
			fade := float32(1.0)
			if st > 0.52 {
				fade = 1 - (st-0.52)/0.48
			}
			colors := [...]ui.Color{
				pal.accent,
				pal.success,
				ui.Hex("#60a5fa"),
				ui.Hex("#fbbf24"),
				ui.Hex("#fb7299"),
			}
			const count = 10
			baseR := r.W * 0.56
			for i := 0; i < count; i++ {
				ang := float64(i)*(2*math.Pi/count) - math.Pi/2 + 0.18
				travel := float32(14 + (i%3)*5)
				px := cx + float32(math.Cos(ang))*(baseR+travel*ease)
				py := cy + float32(math.Sin(ang))*(baseR+travel*ease) + 6*st*st
				dotR := float32(2.3 - 0.7*st)
				var dot ui.Path
				dot.Circle(px, py, max(dotR, 0.8))
				p.FillPath(&dot, colors[i%len(colors)].Alpha(fade*0.85))
			}
		}

		// 3. Soft emerald rounded squircle badge with spring pop-in.
		pop := float32(1)
		if elapsed < 0.42 {
			pop = easeOutBack(float32(elapsed / 0.42))
		}
		bw := r.W * pop
		bh := r.H * pop
		box := ui.Rect{X: cx - bw/2, Y: cy - bh/2, W: bw, H: bh}
		p.Fill(box, pal.successSoft, 15*pop)
		p.Stroke(box, pal.success.Alpha(0.26), 15*pop, 1.1)

		// 4. Self-drawing checkmark stroke via Path.Trim (0.08 -> 0.48s).
		if drawCheck {
			ct := float32(1)
			if elapsed < 0.08 {
				ct = 0
			} else if elapsed < 0.48 {
				ct = easeOutCubic(float32((elapsed - 0.08) / 0.40))
			}
			if ct > 0.01 {
				var check ui.Path
				check.Cap(ui.RoundCap).Join(ui.RoundJoin)
				check.MoveTo(cx-9.5, cy+0.5).LineTo(cx-2.5, cy+7.5).LineTo(cx+10.5, cy-6.5)
				if ct < 1 {
					check.Trim(0, ct)
				}
				p.StrokePath(&check, 3.0, pal.success)
			}
		}
	})
	if !drawCheck {
		badge.Children(func() {
			ui.Icon(c, iconTrash).Size(22, 22).TextColor(pal.success)
		})
	}
}

func (s *setupApp) uninstallReadyView(c *ui.Context, pal setupPalette) {
	s.heroHeader(c, pal, "卸载 Jvideo", "将从当前计算机移除 Jvideo 及其快捷方式", false)

	card := surfaceCard(c, "uninst-card", pal, 18, 14)
	card.Children(func() {
		ui.Column(c.Key("uninst-dir")).Padding(10, 12).Radius(11).Gap(3).
			Background(pal.cardAlt).Border(1, pal.border).Children(func() {
			ui.Text(c, "安装目录").FontSize(11).TextColor(pal.faint)
			ui.Text(c, s.installDir).FontSize(12).TextColor(pal.text).Selectable()
		})

		ui.Row(c.Key("uninst-userdata-row")).Padding(10, 12).Radius(11).Gap(10).AlignItems(ui.Center).
			Background(pal.cardAlt).Border(1, pal.border).Children(func() {
			ui.Column(c.Key("uu-text")).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, "同时清除本机设置与缓存数据").FontSize(13).FontWeight(500).TextColor(pal.text)
				ui.Text(c, "不勾选则保留偏好与登录状态，重装后可自动恢复").FontSize(11.5).TextColor(pal.faint)
			})
			ui.Switch(c.Key("opt-userdata"), &s.removeUserData).Label("同时清除本机设置与缓存数据")
		})

		ui.Row(c.Key("uninst-actions")).Gap(10).Children(func() {
			if secondaryButton(c, "uninst-cancel", "取消", pal).Height(44).Padding(0, 22).Clicked() {
				s.quit()
			}
			btn := primaryButton(c, "uninst-confirm", "确认卸载", pal.danger, pal.dangerLight, pal.dangerDeep, pal.dangerHover, pal.dangerSoft, false).Grow(1)
			if btn.Clicked() {
				s.startUninstall(false)
			}
		})
	})
}

func (s *setupApp) uninstallDoneView(c *ui.Context, pal setupPalette, enteredAt time.Time) {
	card := surfaceCard(c, "uninst-done-card", pal, 24, 18)
	card.Children(func() {
		ui.Row(c.Key("ud-head")).Gap(16).AlignItems(ui.Center).Children(func() {
			celebrationBadge(c, "ud-badge", pal, enteredAt, false)
			ui.Column(c.Key("ud-titles")).Gap(3).Grow(1).MinWidth(0).Children(func() {
				ui.Text(c, "已卸载 Jvideo").FontSize(19).FontWeight(700).TextColor(pal.strong)
				ui.Text(c, "应用文件、快捷方式及系统卸载项已清理完成。").FontSize(12.5).TextColor(pal.muted)
			})
		})
		if primaryButton(c, "ud-close", "完成", pal.accent, pal.accentLight, pal.accentDeep, pal.accentHover, pal.accentShadow, false).Clicked() {
			s.quit()
		}
	})
}

func (s *setupApp) errorView(c *ui.Context, pal setupPalette, errMsg string) {
	title := "安装未能完成"
	if s.uninstallMode {
		title = "卸载未能完成"
	}
	card := surfaceCard(c, "err-card", pal, 24, 16)
	card.Children(func() {
		ui.Row(c.Key("err-head")).Gap(14).AlignItems(ui.Center).Children(func() {
			ui.Box(c.Key("err-badge")).Size(46, 46).Radius(13).Center().Background(pal.dangerSoft).Shrink(0).Children(func() {
				ui.Icon(c, iconAlert).Size(22, 22).TextColor(pal.danger)
			})
			ui.Column(c.Key("err-titles")).Gap(3).Grow(1).MinWidth(0).Children(func() {
				ui.Text(c, title).FontSize(18).FontWeight(700).TextColor(pal.strong)
				ui.Text(c, "请查看下方原因后重试。").FontSize(12.5).TextColor(pal.muted)
			})
		})
		ui.Box(c.Key("err-detail")).Padding(10, 12).Radius(11).Background(pal.cardAlt).Border(1, pal.border).Children(func() {
			ui.Text(c, errMsg).FontSize(12).TextColor(pal.danger).Selectable()
		})
		ui.Row(c.Key("err-actions")).Gap(10).Justify(ui.End).Children(func() {
			if secondaryButton(c, "err-close", "关闭", pal).Height(38).Padding(0, 18).Clicked() {
				s.quit()
			}
			if primaryButton(c, "err-retry", "重试", pal.accent, pal.accentLight, pal.accentDeep, pal.accentHover, pal.accentShadow, false).Height(38).Padding(0, 22).Clicked() {
				if s.uninstallMode {
					s.screen = screenUninstallReady
				} else {
					s.screen = screenInstallReady
				}
			}
		})
	})
}

func primaryButton(c *ui.Context, key, label string, base, light, deep, hover, shadow ui.Color, sheen bool) ui.Element {
	b := ui.ButtonBase(c.Key(key)).Height(44).Center().Radius(12).Clip().Label(label).FocusRing(false)
	hovered := b.Hovered()
	pressed := b.Pressed()

	scaleTarget := float32(1)
	if pressed {
		scaleTarget = 0.985
	} else if hovered {
		scaleTarget = 1.012
	}
	sc := b.AnimateTo("sc", scaleTarget, microAnim)

	topCol := light
	midCol := base
	botCol := deep
	if hovered {
		topCol = hover
		midCol = light
		botCol = base
	}
	cTop := b.AnimateColor("top", topCol, colorAnim)
	cMid := b.AnimateColor("mid", midCol, colorAnim)
	cBot := b.AnimateColor("bot", botCol, colorAnim)

	b.Scale(sc, sc).Shadow(0, 10, 24, -6, shadow).
		InsetShadow(0, 1, 0, 0, white.Alpha(0.24)).
		Draw(func(p *ui.Painter, r ui.Rect) {
			p.FillGradient(r, ui.LinearGradient{
				Angle: 125,
				Oklab: true,
				Stops: []ui.GradientStop{
					{Color: cTop, At: 0},
					{Color: cMid, At: 0.55},
					{Color: cBot, At: 1},
				},
			}, 12)

			if sheen && !p.Preferences().ReduceMotion {
				// Gentle periodic highlight glide across the primary CTA.
				const cycleMs = 4600
				const glideMs = 950
				ms := p.Now().UnixMilli() % cycleMs
				if ms < glideMs {
					t := easeOutCubic(float32(ms) / float32(glideMs))
					bandW := max(r.W*0.36, 110)
					sx := r.X - bandW + (r.W+bandW*1.6)*t
					p.Clip(r, 12, func() {
						p.FillGradient(ui.Rect{X: sx, Y: r.Y, W: bandW, H: r.H}, ui.LinearGradient{
							Angle: 108,
							Stops: []ui.GradientStop{
								{Color: ui.Transparent, At: 0},
								{Color: white.Alpha(0.24), At: 0.5},
								{Color: ui.Transparent, At: 1},
							},
						}, 0)
					})
					p.AnimationFrameRate(60)
				} else {
					p.After(time.Duration(cycleMs-ms) * time.Millisecond)
				}
			}
		})

	return b.Children(func() {
		ui.Text(c, label).FontSize(14.5).FontWeight(600).TextColor(white).SingleLine()
	})
}

func secondaryButton(c *ui.Context, key, label string, pal setupPalette) ui.Element {
	b := ui.ButtonBase(c.Key(key)).Center().Radius(11).Label(label).FocusRing(false).Border(1, pal.border)
	fill := pal.cardAlt
	scaleTarget := float32(1)
	if b.Pressed() {
		fill = pal.press
		scaleTarget = 0.98
	} else if b.Hovered() {
		fill = pal.hover
		scaleTarget = 1.01
	}
	sc := b.AnimateTo("sc", scaleTarget, microAnim)
	b.Background(b.AnimateColor("bg", fill, colorAnim)).Scale(sc, sc)
	return b.Children(func() {
		ui.Text(c, label).FontSize(13).FontWeight(500).TextColor(pal.text).SingleLine()
	})
}

func optionCheck(c *ui.Context, key, label string, val *bool, pal setupPalette) {
	b := ui.ButtonBase(c.Key(key)).Role(ui.RoleCheckBox).Checked(*val).Label(label).
		Gap(8).AlignItems(ui.Center).Padding(3, 2).Radius(6).FocusRing(false)
	b.Children(func() {
		box := ui.Box(c.Key(key+"-box")).Size(16, 16).Radius(5).Center().Shrink(0)
		targetBg := pal.inputBg
		if *val {
			targetBg = pal.accent
		}
		box.Background(box.AnimateColor("bg", targetBg, colorAnim))
		if *val {
			pop := box.AnimateTo("pop", 1, microAnim)
			box.Scale(pop, pop).Children(func() {
				ui.Icon(c, iconCheck).Size(11, 11).TextColor(white)
			})
		} else {
			box.AnimateTo("pop", 0.92, microAnim)
			box.Border(1.2, pal.inputBorder)
		}
		ui.Text(c, label).FontSize(12.5).TextColor(pal.text).SingleLine()
	})
	if b.Clicked() {
		*val = !*val
	}
}

func easeOutCubic(t float32) float32 {
	if t <= 0 {
		return 0
	}
	if t >= 1 {
		return 1
	}
	inv := 1 - t
	return 1 - inv*inv*inv
}

func easeOutBack(t float32) float32 {
	if t <= 0 {
		return 0
	}
	if t >= 1 {
		return 1
	}
	const c1 = 1.70158
	const c3 = c1 + 1
	x := t - 1
	return 1 + c3*x*x*x + c1*x*x
}
