package sdk

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
)

const (
	commentListPath    = "/aweme/v2/comment/list/"
	commentRepliesPath = "/aweme/v1/comment/list/reply/"
)

// Comments fetches a page of a post's comments via GET /aweme/v2/comment/list/.
// It is the JSON as Douyin gives it, whose entries are those of the web's list.
func (c *Client) Comments(ctx context.Context, awemeID string, cursor, count int) ([]byte, error) {
	if awemeID == "" {
		return nil, fmt.Errorf("%w: aweme_id is required", ErrInvalidOptions)
	}
	return c.commentPage(ctx, commentListPath, [][2]string{{"aweme_id", awemeID}}, cursor, count)
}

// CommentReplies fetches a page of a comment's replies via GET
// /aweme/v1/comment/list/reply/, as Comments does.
func (c *Client) CommentReplies(ctx context.Context, awemeID, commentID string, cursor, count int) ([]byte, error) {
	if awemeID == "" || commentID == "" {
		return nil, fmt.Errorf("%w: aweme_id and comment_id are required", ErrInvalidOptions)
	}
	return c.commentPage(ctx, commentRepliesPath, [][2]string{{"item_id", awemeID}, {"comment_id", commentID}}, cursor, count)
}

func (c *Client) commentPage(ctx context.Context, path string, query [][2]string, cursor, count int) ([]byte, error) {
	query = append(query, [2]string{"cursor", strconv.Itoa(cursor)}, [2]string{"count", strconv.Itoa(count)})
	body, err := c.signedRequest(ctx, http.MethodGet, c.apiOrigin, path, query, "", nil)
	if err != nil {
		return nil, err
	}
	return body, checkJSONStatus(body, path)
}

// checkJSONStatus is the refusal a JSON answer of status 200 holds, if any.
func checkJSONStatus(body []byte, path string) error {
	var env struct {
		StatusCode  int32  `json:"status_code"`
		StatusMsg   string `json:"status_msg"`
		VerifyCheck string `json:"verify_check"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		return err
	}
	if env.VerifyCheck != "" {
		return &APIError{HTTPStatus: 200, StatusCode: 10000, StatusMsg: "verify required", Path: path}
	}
	if env.StatusCode != 0 {
		return &APIError{HTTPStatus: 200, StatusCode: env.StatusCode, StatusMsg: env.StatusMsg, Path: path}
	}
	return nil
}
