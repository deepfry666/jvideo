package app

import "slices"

// volumeMaxSteps are the ceilings 超 100% 音量增益 offers, in percent (#153).
var volumeMaxSteps = []int{150, 200, 300, 400, 500}

const defaultVolumeMax = 300

// normalizeVolumeMax is pct, or the default for one settings.json should not hold.
func normalizeVolumeMax(pct int) int {
	if slices.Contains(volumeMaxSteps, pct) {
		return pct
	}
	return defaultVolumeMax
}

// maxVolume is the most the volume goes to: 1, or more once 超 100% 音量增益
// is on. The players boost over 1 in software under a limiter (media.softBoost).
func (a *app) maxVolume() float64 {
	if !a.volumeBoost {
		return 1
	}
	return float64(normalizeVolumeMax(a.volumeMaxPct)) / 100
}

// setVolumeBoost turns 超 100% 音量增益 on or off at a ceiling of pct, and
// brings every volume over the new ceiling down to it.
func (a *app) setVolumeBoost(on bool, pct int) {
	a.volumeBoost, a.volumeMaxPct = on, normalizeVolumeMax(pct)
	if a.split.sideVolumeSet {
		a.split.sideVolume = min(a.split.sideVolume, a.maxVolume())
	}
	if a.bili != nil {
		for _, bw := range a.bili.windows {
			bw.setVolume(bw.volume, bw.muted)
		}
	}
	if a.liveVolume > a.maxVolume() {
		a.liveVolume = a.maxVolume()
	}
	a.vodVolume = min(a.vodVolume, a.maxVolume())
	a.applyVolume(a.volume, a.muted)
}
