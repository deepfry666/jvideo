//go:build !windows && (!darwin || ios)

package media

// boostLive leaves the sound as it is: live_boost.go has no codecs here.
func boostLive(_ *flvPlan, cut liveCutter) (liveCutter, func()) { return cut, func() {} }
