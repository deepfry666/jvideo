package model

import "douyin/internal/opendy/internal/protocol/wirepb"

// FromWireFeed converts a decoded Protobuf FeedResponse into a domain FeedPage.
func FromWireFeed(resp *wirepb.FeedResponse) *FeedPage {
	if resp == nil {
		return &FeedPage{}
	}
	page := &FeedPage{
		MinCursor:          resp.MinCursor,
		MaxCursor:          resp.MaxCursor,
		HasMore:            resp.HasMore,
		RequestID:          resp.RequestID,
		ImprID:             resp.ImprID,
		EnableReRank:       resp.EnableReRank,
		SatiParamForPitaya: resp.SatiParamForPitaya,
	}
	if len(resp.Items) > 0 {
		page.Items = make([]Aweme, 0, len(resp.Items))
		for _, item := range resp.Items {
			page.Items = append(page.Items, FromWireAweme(item))
		}
	}
	return page
}

// FromWireAweme converts a wirepb.Aweme into a domain Aweme.
func FromWireAweme(w wirepb.Aweme) Aweme {
	a := Aweme{
		ID:         w.ID,
		Desc:       w.Desc,
		CreateTime: w.CreateTime,
		AwemeType:  w.AwemeType,
		Duration:   w.Duration,
		IsAd:       w.IsAd,
		Collected:  w.CollectStatus != 0,
		Digged:     w.UserDigged != 0,
		RiskNotice: w.RiskNotice,
		Author:     fromWireUser(w.Author),
		Stats: Statistics{
			PlayCount:    w.Stats.PlayCount,
			DiggCount:    w.Stats.DiggCount,
			CommentCount: w.Stats.CommentCount,
			ShareCount:   w.Stats.ShareCount,
			CollectCount: w.Stats.CollectCount,
		},
	}
	if w.Video != nil {
		a.Video = fromWireVideo(w.Video)
		if a.Duration == 0 {
			a.Duration = a.Video.Duration
		}
	}
	if w.Music != nil {
		a.Music = &Music{
			ID:       w.Music.ID,
			Title:    w.Music.Title,
			Author:   w.Music.Author,
			PlayURLs: cloneStrings(w.Music.PlayURLs),
			Duration: w.Music.Duration,
		}
	}
	if len(w.Images) > 0 {
		photos := make([]Photo, 0, len(w.Images))
		for _, img := range w.Images {
			p := Photo{
				URLs:         cloneStrings(img.URLs),
				DownloadURLs: cloneStrings(img.DownloadURLs),
				Width:        img.Width,
				Height:       img.Height,
			}
			if img.LiveVideo != nil {
				p.LiveVideo = fromWireVideo(img.LiveVideo)
			}
			photos = append(photos, p)
		}
		a.PhotoAlbum = &PhotoAlbum{Photos: photos, Music: a.Music}
	}
	if w.LiveRoom != nil {
		a.LiveRoom = &LiveRoom{
			RoomID:  w.LiveRoom.RoomID,
			RawData: w.LiveRoom.RawData,
		}
	}
	if w.Mix != nil {
		a.Mix = &MixInfo{
			MixID:     w.Mix.MixID,
			MixName:   w.Mix.MixName,
			Episode:   w.Mix.Episode,
			UpdatedTo: w.Mix.UpdatedTo,
		}
	}
	if w.Series != nil {
		a.Series = &SeriesInfo{
			SeriesID:  w.Series.SeriesID,
			Name:      w.Series.Name,
			Episode:   w.Series.Episode,
			UpdatedTo: w.Series.UpdatedTo,
		}
	}
	if len(w.Chapters) > 0 {
		a.Chapters = make([]Chapter, 0, len(w.Chapters))
		for _, ch := range w.Chapters {
			a.Chapters = append(a.Chapters, Chapter{Desc: ch.Desc, Timestamp: ch.Timestamp})
		}
	}
	if len(w.CoCreators) > 0 {
		a.CoCreators = make([]CoCreator, 0, len(w.CoCreators))
		for _, cc := range w.CoCreators {
			a.CoCreators = append(a.CoCreators, CoCreator{
				UID:          cc.UID,
				SecUID:       cc.SecUID,
				Nickname:     cc.Nickname,
				RoleTitle:    cc.RoleTitle,
				AvatarURL:    firstString(cc.AvatarURLs),
				AvatarURLs:   cloneStrings(cc.AvatarURLs),
				FollowStatus: cc.FollowStatus,
			})
		}
	}
	if len(w.TextExtras) > 0 {
		a.TextExtras = make([]TextExtra, 0, len(w.TextExtras))
		for _, te := range w.TextExtras {
			a.TextExtras = append(a.TextExtras, TextExtra{
				Start:   te.Start,
				End:     te.End,
				Type:    te.Type,
				UserID:  te.UserID,
				SecUID:  te.SecUID,
				Hashtag: te.Hashtag,
			})
		}
	}
	return a
}

func fromWireUser(u wirepb.User) User {
	return User{
		UID:          u.UID,
		SecUID:       u.SecUID,
		Nickname:     u.Nickname,
		Signature:    u.Signature,
		UniqueID:     u.UniqueID,
		ShortID:      u.ShortID,
		AvatarURL:    firstString(u.AvatarURLs),
		AvatarURLs:   cloneStrings(u.AvatarURLs),
		FollowStatus: u.FollowStatus,
	}
}

func fromWireVideo(v *wirepb.Video) *Video {
	if v == nil {
		return nil
	}
	out := &Video{
		Duration:        v.Duration,
		Width:           v.Width,
		Height:          v.Height,
		Meta:            v.Meta,
		PlayAddr:        fromWireURLAddr(v.PlayAddr),
		CoverURL:        firstString(v.Cover.URLs),
		OriginCoverURL:  firstString(v.OriginCover.URLs),
		DynamicCoverURL: firstString(v.DynamicCover.URLs),
	}
	if len(v.BitRates) > 0 {
		out.Streams = make([]PlayStream, 0, len(v.BitRates))
		for _, br := range v.BitRates {
			ps := fromWireURLAddr(br.PlayAddr)
			ps.GearName = br.GearName
			ps.Quality = br.Quality
			ps.BitRate = br.BitRate
			ps.IsH265 = br.IsH265 != 0
			ps.Format = br.Format
			out.Streams = append(out.Streams, ps)
		}
	}
	if len(v.BigThumbs) > 0 {
		t := v.BigThumbs[0]
		out.SeekPreview = &SeekPreview{Count: t.Count, Width: t.Width, Height: t.Height, Cols: t.Cols, Rows: t.Rows,
			Interval: t.Interval, URLs: cloneStrings(t.URLs)}
	}
	return out
}

func fromWireURLAddr(a wirepb.URLAddr) PlayStream {
	return PlayStream{
		URI:      a.URI,
		URLs:     cloneStrings(a.URLs),
		Width:    a.Width,
		Height:   a.Height,
		DataSize: a.DataSize,
	}
}

func firstString(s []string) string {
	for _, v := range s {
		if v != "" {
			return v
		}
	}
	return ""
}

func cloneStrings(s []string) []string {
	if len(s) == 0 {
		return nil
	}
	out := make([]string, len(s))
	copy(out, s)
	return out
}
