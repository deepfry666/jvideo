package model

// User represents a Douyin account summary attached to posts.
type User struct {
	UID          string
	SecUID       string
	Nickname     string
	Signature    string
	UniqueID     string
	ShortID      string
	AvatarURL    string
	AvatarURLs   []string
	FollowStatus int32
}

// Handle returns the user's display handle (UniqueID if set, else ShortID).
func (u User) Handle() string {
	if u.UniqueID != "" {
		return u.UniqueID
	}
	return u.ShortID
}
