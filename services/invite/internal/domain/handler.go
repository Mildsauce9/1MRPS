package domain

import (
	"1MRPS/shared/json"
	"net/http"
)

type inviteRequest struct {
	UserID  string   `json:"user_id"`
	Invited []string `json:"invited"`
}

func HandleInviteRequest(w http.ResponseWriter, r *http.Request) {
	var reqBody inviteRequest
	if err := json.DecodeJsonRequest(w, r, &reqBody); err != nil {
		return // DecodeJsonRequest already wrote the 400 response
	}
	// Process the invite request
	w.Write([]byte("Invite request processed successfully"))
}
