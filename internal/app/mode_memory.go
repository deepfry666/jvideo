package app

// Page stacks, positions and pause state belong to the players. Only the
// main window's presentation is shared.
type modeStage uint8

const (
	modeStageNormal modeStage = iota
	modeStageTheater
	modeStageFullScreen
)

type modeMemory struct {
	stage       modeStage
	theaterPrev bool // layout to return to on a second fullscreen toggle (#24)
}

// A suspended player has no decoder. Check its page and retained player
// instead, both when leaving and after the destination has swapped in.
func (a *app) canRestoreModeStage() bool {
	if !a.showsPlayer() {
		return false
	}
	switch a.mode {
	case modeDouyin:
		p := a.cur()
		return p.idx >= 0 && p.idx < len(p.list) && p.list[p.idx] != nil
	case modeHongguo:
		return a.hg.player != nil
	case modeBili:
		return a.biliPlaying() && a.bili.player != nil || a.biliLivePlaying() && a.bili.live != nil
	default:
		return false
	}
}

// playerStage is how large the user has the main window's player now.
func (a *app) playerStage() modeMemory {
	switch {
	case a.videoFull():
		return modeMemory{stage: modeStageFullScreen, theaterPrev: a.theaterPrev}
	case a.theater && !a.autoTheater:
		return modeMemory{stage: modeStageTheater}
	}
	return modeMemory{}
}

func (a *app) rememberModeStage() {
	if a.split.on {
		return
	}
	m := a.playerStage()
	if m.stage == modeStageNormal || !a.canRestoreModeStage() {
		delete(a.modeMemory, a.mode)
		return
	}
	if a.modeMemory == nil {
		a.modeMemory = make(map[appMode]modeMemory)
	}
	a.modeMemory[a.mode] = m
}

func (a *app) resumeMainMode(next appMode, returning bool) {
	// Stream openers capture pauseOnOpen synchronously, before launching
	// their workers. Limit the retained pause to this reopen so a new video
	// or episode still starts normally. Short feeds own pause.
	if !a.isShortVideo() && a.showsPlayer() {
		_, playing := a.mainPlayControl()
		a.reopeningPaused = !playing
	}
	a.enterMode(next)
	a.reopeningPaused = false

	var m modeMemory
	if returning && !a.split.on && a.canRestoreModeStage() {
		m = a.modeMemory[a.mode]
	}
	a.applyModeStage(m)
}

func (a *app) applyModeStage(m modeMemory) {
	// Avoid an OS exit/enter animation between two fullscreen players.
	full := m.stage == modeStageFullScreen
	if full && a.portrait {
		a.exitPortrait()
	}
	a.takeScreen(full)
	a.theater = m.stage != modeStageNormal
	a.theaterPrev, a.autoTheater = m.theaterPrev, false
}
