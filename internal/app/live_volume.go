package app

// syncLiveVolume changes to the volume live streams keep of their own as one
// comes to show, and back to the videos' as it goes (直播单独记住音量, #259).
func (a *app) syncLiveVolume() {
	live := a.liveOwnVolume && a.liveShowing()
	if live == a.liveVolumeOn {
		return
	}
	a.liveVolumeOn = live
	if live {
		a.vodVolume = a.volume
		if a.liveVolume <= 0 { // none yet: from where the videos are
			a.liveVolume = a.volume
		}
		a.applyVolume(a.liveVolume, a.muted)
		return
	}
	a.liveVolume = a.volume
	a.applyVolume(a.vodVolume, a.muted)
}
