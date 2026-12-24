package model

import (
	"maps"
	"time"
)

// Profile holds the locally generated identifiers and server-assigned
// device/install IDs for an anonymous Douyin App installation.
type Profile struct {
	CDID           string    `json:"cdid"`
	OpenUDID       string    `json:"openudid"`
	ClientUDID     string    `json:"clientudid"`
	OAID           string    `json:"oaid"`
	ReqID          string    `json:"req_id"`
	DeviceID       string    `json:"device_id,omitempty"`
	InstallID      string    `json:"install_id,omitempty"`
	DeviceToken    string    `json:"device_token,omitempty"`
	KlinkEGDI      string    `json:"klink_egdi,omitempty"`
	TTReq          string    `json:"ttreq,omitempty"`
	StoreRegion    string    `json:"store_region,omitempty"`
	StoreRegionSrc string    `json:"store_region_src,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
	Device         *Device   `json:"device,omitempty"`
}

// Registered reports whether this profile has valid server-assigned IDs.
func (p *Profile) Registered() bool {
	return p != nil &&
		p.DeviceID != "" && p.DeviceID != "0" &&
		p.InstallID != "" && p.InstallID != "0"
}

// Clone returns a deep copy of p.
func (p *Profile) Clone() *Profile {
	if p == nil {
		return nil
	}
	cp := *p
	if p.Device != nil {
		d := *p.Device
		cp.Device = &d
	}
	return &cp
}

// Session is the login App API calls carry, none if it has no cookies.
type Session struct{ Cookies map[string]string }

// Clone returns a deep copy of s.
func (s Session) Clone() Session { return Session{maps.Clone(s.Cookies)} }
