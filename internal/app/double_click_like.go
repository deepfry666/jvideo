package app

import (
	"fmt"
	"math"
	"time"

	"github.com/egoist/mygo/ui"
)

const (
	// pictureDoubleClickDelay is how long a single tap on a non-live Douyin
	// video (mouse click or Space) waits before toggling play/pause, so a
	// double-click/double-tap likes without pausing playback or flashing the
	// play icon. 320 ms covers relaxed desktop/trackpad double-clicks while
	// staying below the 500 ms OS double-click threshold.
	pictureDoubleClickDelay = 320 * time.Millisecond

	// pictureLikeBurstWindow lets rapid follow-up taps after a double-click
	// (3rd, 4th, ...) keep spawning floating hearts without pausing playback.
	pictureLikeBurstWindow = 400 * time.Millisecond

	// pictureDoubleClickSlop is the max pointer travel (DIPs) between two taps
	// that still counts as a double-click even when minor mouse drift resets the
	// platform click counter.
	pictureDoubleClickSlop = 32

	// likeHeartDuration is the lifetime of one floating double-click heart.
	likeHeartDuration = 750 * time.Millisecond

	likeHeartSize = float32(88)
	maxLikeHearts = 16
)

// likeHeartAngles cycles subtle tilt angles across successive double-click hearts.
var likeHeartAngles = [...]float32{-16, 15, -9, 19, -13, 8, -18, 12}

type dyDoubleClick int

const (
	doubleLike dyDoubleClick = iota
	doubleFullscreen
	doublePlayPause
	doubleNone
	doubleLocalBookmark
)

// lastPictureToggle records a single-click play/pause that just settled, so a
// slower OS double-click (past pictureDoubleClickDelay, still reported with
// ev.Clicks >= 2) can undo or absorb the toggle cleanly (#838).
type lastPictureToggle struct {
	page    *page
	slot    *slot
	nav     time.Time
	x, y    float32
	at      time.Time
	toggled bool
}

type pendingPictureClick struct {
	page *page
	slot *slot
	nav  time.Time
	x, y float32
	due  time.Time
	// absorbed is the window-activating click cameBack's auto-resume took
	// (#510): a second click still likes, but settling it does not pause.
	absorbed bool
}

type likeHeartBurst struct {
	page  *page
	slot  *slot
	nav   time.Time
	until time.Time
}

// spaceTap tracks Space key taps on a short video so a single tap waits
// pictureDoubleClickDelay before toggling play/pause, and a double tap (plus
// rapid follow-up burst taps) likes the video at the center of the frame
// without ever pausing playback or flashing the play icon (#391).
type spaceTap struct {
	page       *page
	slot       *slot
	nav        time.Time
	due        time.Time // pending single-tap play/pause deadline
	burstUntil time.Time // follow-up taps before this keep spawning hearts
	held       bool      // true while Space stays held down without a key release
}

// pressSpacePlayPause handles Space in short-video playback: on a non-live
// Douyin video, a single tap waits pictureDoubleClickDelay before toggling
// play/pause so a second tap likes (without unliking) and bursts a centered
// heart without briefly pausing playback (#391). Key auto-repeat while held is
// ignored so holding Space never triggers a false double-tap like.
func (a *app) pressSpacePlayPause(c *ui.Context) {
	if c.ShortcutRepeated() || a.spaceTap.held {
		return
	}
	held := c.KeyDown(ui.KeySpace)
	s := a.shownVideo()
	if !a.canDoubleClickLike(s) {
		a.toggle()
		a.spaceTap = spaceTap{held: held}
		return
	}
	a.blurClick.cancelArmed()
	a.clearPendingPictureClick()
	now := c.Now()
	p, nav := a.cur(), a.lastNav
	tap := a.spaceTap
	if tap.page == p && tap.slot == s && tap.nav == nav {
		if !tap.burstUntil.IsZero() && now.Before(tap.burstUntil) {
			a.likeAndSpawnHeart(p, s, a.pictureBounds.W/2, a.pictureBounds.H/2, now)
			a.spaceTap = spaceTap{page: p, slot: s, nav: nav, burstUntil: now.Add(pictureLikeBurstWindow), held: held}
			return
		}
		if !tap.due.IsZero() && !now.After(tap.due) {
			a.likeAndSpawnHeart(p, s, a.pictureBounds.W/2, a.pictureBounds.H/2, now)
			a.spaceTap = spaceTap{page: p, slot: s, nav: nav, burstUntil: now.Add(pictureLikeBurstWindow), held: held}
			return
		}
	}
	a.spaceTap = spaceTap{
		page: p,
		slot: s,
		nav:  nav,
		due:  now.Add(pictureDoubleClickDelay),
		held: held,
	}
	c.After(pictureDoubleClickDelay)
}

// settleSpaceTap commits a pending single Space play/pause toggle once
// pictureDoubleClickDelay has elapsed without a second Space tap.
func (a *app) settleSpaceTap(c *ui.Context, p *page) {
	tap := a.spaceTap
	if tap.due.IsZero() {
		return
	}
	if a.mode != modeDouyin || a.pipOn || tap.page != p || a.cur() != p || tap.slot != a.shownVideo() || tap.nav != a.lastNav {
		a.clearPendingSpaceTap()
		return
	}
	if wait := tap.due.Sub(c.Now()); wait >= time.Millisecond {
		c.After(wait)
		return
	}
	a.clearPendingSpaceTap()
	a.toggle()
}

type likeHeart struct {
	id      int
	page    *page
	slot    *slot
	nav     time.Time
	x, y    float32
	angle   float32
	started time.Time
}

func (a *app) canDoubleClickLike(s *slot) bool {
	return a.mode == modeDouyin && !a.pipOn && s != nil && s.v.Live == nil
}

func (a *app) clearPendingPictureClick() {
	a.pendingPictureClick = pendingPictureClick{}
}

func (a *app) clearPendingSpaceTap() {
	a.spaceTap = spaceTap{held: a.spaceTap.held}
}

func (a *app) clearPictureClicks() {
	a.pendingPictureClick = pendingPictureClick{}
	a.lastPictureToggle = lastPictureToggle{}
	a.clearPendingSpaceTap()
	a.likeBurst = likeHeartBurst{}
	a.likeHearts = nil
}

func (a *app) pictureEventNow(ev ui.InputEvent) time.Time {
	if !ev.Time.IsZero() {
		return ev.Time
	}
	return a.clockNow()
}

// handlePictureClick disambiguates single-click play/pause from the configured
// mouse double-click action (like, fullscreen, play/pause, or none) on Douyin's
// video stage (#838). Live rooms wake the stage HUD on click without pausing.
func (a *app) handlePictureClick(p *page, s *slot, downAt time.Time, ev ui.InputEvent) {
	a.clearPendingSpaceTap()
	if s != nil && s.v.Live != nil {
		a.clearPendingPictureClick()
		a.lastPictureToggle = lastPictureToggle{}
		a.stageHUD.wake = true
		a.keepLiveRoom()
		return
	}
	if !a.canDoubleClickLike(s) {
		a.clearPendingPictureClick()
		a.lastPictureToggle = lastPictureToggle{}
		return
	}
	action := a.douyinDoubleClick
	if ev.Pointer != ui.PointerMouse {
		action = doubleLike
	}
	if action == doubleNone {
		a.clearPendingPictureClick()
		a.lastPictureToggle = lastPictureToggle{}
		a.likeBurst = likeHeartBurst{}
		a.toggle()
		return
	}
	now := a.pictureEventNow(ev)
	if downAt.IsZero() {
		downAt = now
	}
	nav := a.lastNav

	// Rapid follow-up clicks after a double-click like keep spawning hearts without pausing.
	if action == doubleLike {
		if b := a.likeBurst; !b.until.IsZero() && b.page == p && b.slot == s && b.nav == nav && downAt.Before(b.until) {
			a.clearPendingPictureClick()
			a.lastPictureToggle = lastPictureToggle{}
			a.triggerDoubleClickLike(p, s, ev.X, ev.Y, now)
			return
		}
	}

	// Nor do they pause a video just put in 本地收藏.
	if action == doubleLocalBookmark {
		if b := &a.likeBurst; !b.until.IsZero() && b.page == p && b.slot == s && b.nav == nav && downAt.Before(b.until) {
			b.until = now.Add(pictureLikeBurstWindow)
			return
		}
	}

	// Second click matching a pending single click: cancel the deferred pause and run action.
	if pc := a.pendingPictureClick; !pc.due.IsZero() && pc.page == p && pc.slot == s && pc.nav == nav && !downAt.After(pc.due) {
		ddx, ddy := float64(ev.X-pc.x), float64(ev.Y-pc.y)
		if ev.Clicks >= 2 || math.Hypot(ddx, ddy) <= pictureDoubleClickSlop {
			a.clearPendingPictureClick()
			a.lastPictureToggle = lastPictureToggle{}
			switch action {
			case doubleFullscreen:
				a.toggleFullScreen()
			case doublePlayPause:
				a.toggle()
			case doubleLocalBookmark:
				a.doubleClickBookmark(p, s, now)
			default:
				a.triggerDoubleClickLike(p, s, ev.X, ev.Y, now)
			}
			return
		}
	}

	// Late second click: the single click already settled, but the OS still pairs it as a double-click.
	// Keep doubleLike strictly inside pictureDoubleClickDelay so a slow click after pausing resumes playback.
	if lt := a.lastPictureToggle; action != doubleLike && ev.Clicks >= 2 && !lt.at.IsZero() && lt.page == p && lt.slot == s && lt.nav == nav && downAt.Sub(lt.at) <= 600*time.Millisecond {
		ddx, ddy := float64(ev.X-lt.x), float64(ev.Y-lt.y)
		if math.Hypot(ddx, ddy) <= pictureDoubleClickSlop {
			a.lastPictureToggle = lastPictureToggle{}
			switch action {
			case doublePlayPause:
				if !lt.toggled {
					a.toggle()
				}
			case doubleFullscreen:
				if lt.toggled {
					a.toggle()
				}
				a.toggleFullScreen()
			case doubleLocalBookmark:
				if lt.toggled {
					a.toggle()
				}
				a.doubleClickBookmark(p, s, now)
			}
			return
		}
	}

	// First click: wait pictureDoubleClickDelay to confirm no second click arrives.
	a.likeBurst = likeHeartBurst{}
	a.lastPictureToggle = lastPictureToggle{}
	a.pendingPictureClick = pendingPictureClick{
		page: p,
		slot: s,
		nav:  nav,
		x:    ev.X,
		y:    ev.Y,
		due:  now.Add(pictureDoubleClickDelay),
	}
}

// absorbPictureClick takes the click that activated the window right after
// cameBack resumed playback (#510): it does not pause, but on a video a
// double click can still run the configured action, unless disabled.
func (a *app) absorbPictureClick(p *page, s *slot, ev ui.InputEvent) {
	a.clearPendingSpaceTap()
	a.likeBurst = likeHeartBurst{}
	a.lastPictureToggle = lastPictureToggle{}
	if s != nil && s.v.Live != nil {
		a.clearPendingPictureClick()
		a.stageHUD.wake = true
		a.keepLiveRoom()
		return
	}
	if !a.canDoubleClickLike(s) || (ev.Pointer == ui.PointerMouse && a.douyinDoubleClick == doubleNone) {
		a.clearPendingPictureClick()
		return
	}
	a.pendingPictureClick = pendingPictureClick{
		page:     p,
		slot:     s,
		nav:      a.lastNav,
		x:        ev.X,
		y:        ev.Y,
		due:      a.pictureEventNow(ev).Add(pictureDoubleClickDelay),
		absorbed: true,
	}
}

// doubleClickBookmark puts s in 本地收藏, and has the clicks right after do no more.
func (a *app) doubleClickBookmark(p *page, s *slot, now time.Time) {
	a.likeBurst = likeHeartBurst{page: p, slot: s, nav: a.lastNav, until: now.Add(pictureLikeBurstWindow)}
	a.localBookmarkOn(s)
}

// triggerDoubleClickLike arms the follow-up mouse-click burst window and
// spawns a floating heart at (x, y).
func (a *app) triggerDoubleClickLike(p *page, s *slot, x, y float32, now time.Time) {
	a.likeBurst = likeHeartBurst{
		page:  p,
		slot:  s,
		nav:   a.lastNav,
		until: now.Add(pictureLikeBurstWindow),
	}
	a.likeAndSpawnHeart(p, s, x, y, now)
}

// likeAndSpawnHeart likes s if not already liked (double-tap never unlikes,
// matching Douyin's convention) and spawns a floating heart at (x, y).
func (a *app) likeAndSpawnHeart(p *page, s *slot, x, y float32, now time.Time) {
	if !s.v.Liked {
		a.like(s)
	}
	a.likeHeartSeq++
	h := likeHeart{
		id:      a.likeHeartSeq,
		page:    p,
		slot:    s,
		nav:     a.lastNav,
		x:       x,
		y:       y,
		angle:   likeHeartAngles[(a.likeHeartSeq-1)%len(likeHeartAngles)],
		started: now,
	}
	if len(a.likeHearts) >= maxLikeHearts {
		copy(a.likeHearts, a.likeHearts[1:])
		a.likeHearts[len(a.likeHearts)-1] = h
	} else {
		a.likeHearts = append(a.likeHearts, h)
	}
}

// settlePictureClick commits a pending single-click play/pause toggle once
// pictureDoubleClickDelay has elapsed without a second click.
func (a *app) settlePictureClick(c *ui.Context, p *page) {
	pc := a.pendingPictureClick
	if pc.due.IsZero() {
		return
	}
	if a.mode != modeDouyin || a.pipOn || pc.page != p || a.cur() != p || pc.slot != a.shownVideo() || pc.nav != a.lastNav {
		a.clearPendingPictureClick()
		return
	}
	// If a second press is already in progress on the picture, let its release
	// resolve whether it is a double-click rather than pausing mid-press.
	if a.picturePress.page == p {
		return
	}
	// c.After has 1 ms timer resolution; treat sub-millisecond remainders
	// (e.g. 15 frames at 60 Hz = 249.99999 ms vs 250 ms) as due.
	if wait := pc.due.Sub(c.Now()); wait >= time.Millisecond {
		c.After(wait)
		return
	}
	a.clearPendingPictureClick()
	toggled := false
	if !pc.absorbed {
		a.toggle()
		toggled = true
	}
	a.lastPictureToggle = lastPictureToggle{
		page:    pc.page,
		slot:    pc.slot,
		nav:     pc.nav,
		x:       pc.x,
		y:       pc.y,
		at:      c.Now(),
		toggled: toggled,
	}
}

// likeHeartPose maps animation progress t in [0, 1] to scale, opacity, and
// drift (dx, dy) in DIPs for a Douyin-style pop-and-float heart.
func likeHeartPose(t, angleDeg float32) (scale, opacity, dx, dy float32) {
	t = min(max(t, 0), 1)
	switch {
	case t < 0.06:
		opacity = 0.75 + 0.25*(t/0.06)
	case t < 0.52:
		opacity = 1
	default:
		u := (t - 0.52) / 0.48
		opacity = 1 - u*u
	}
	switch {
	case t < 0.14:
		u := t / 0.14
		e := 1 - (1-u)*(1-u)*(1-u)
		scale = 0.45 + 0.75*e
	case t < 0.26:
		u := (t - 0.14) / 0.12
		e := u * u * (3 - 2*u)
		scale = 1.20 - 0.20*e
	case t < 0.52:
		scale = 1
	default:
		u := (t - 0.52) / 0.48
		e := 1 - (1-u)*(1-u)
		scale = 1 + 0.42*e
	}
	if t > 0.26 {
		u := (t - 0.26) / 0.74
		lift := 78 * u * u
		dy = -lift
		dx = lift * float32(math.Sin(float64(angleDeg)*math.Pi/180)) * 0.35
	}
	return scale, opacity, dx, dy
}

func (a *app) drawLikeHearts(c *ui.Context, p *page, s *slot) {
	if len(a.likeHearts) == 0 {
		return
	}
	if a.mode != modeDouyin || a.pipOn || s == nil {
		a.likeHearts = nil
		return
	}
	now := c.Now()
	nav := a.lastNav
	kept := a.likeHearts[:0]
	for _, h := range a.likeHearts {
		if h.page != p || h.slot != s || h.nav != nav {
			continue
		}
		if now.Sub(h.started) >= likeHeartDuration+200*time.Millisecond {
			continue
		}
		hb := ui.Box(c.Key(fmt.Sprintf("like-heart-%d", h.id))).
			Absolute().
			Size(likeHeartSize, likeHeartSize).
			Center().
			ZIndex(18).
			PassThrough()
		if started := ui.Local(hb, "started", func() bool { return false }); !*started {
			hb.Jump("t", 0)
			*started = true
		}
		t := hb.AnimateTo("t", 1, ui.Animation{Duration: likeHeartDuration, Ease: ui.Linear})
		if t >= 0.999 {
			continue
		}
		scale, opacity, dx, dy := likeHeartPose(t, h.angle)
		hb.Left(h.x-likeHeartSize/2+dx).
			Top(h.y-likeHeartSize/2+dy).
			Scale(scale, scale).
			Rotate(h.angle).
			Opacity(opacity)
		hb.Children(func() {
			ui.Icon(c, iconHeartFill).Absolute().Top(3).Left(0).Size(likeHeartSize, likeHeartSize).
				TextColor(ui.RGBA(0, 0, 0, 0.26)).PassThrough()
			ui.Icon(c, iconHeartFill).Size(likeHeartSize, likeHeartSize).
				TextColor(douyinAccent).PassThrough()
		})
		kept = append(kept, h)
	}
	a.likeHearts = kept
}
