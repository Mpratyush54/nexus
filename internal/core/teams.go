package core

// teams.go: nx_call routes for teams & projects (docs/teams-projects-api.md).

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
)

// memberBody is {email|user_id, role?} for project and org member adds.
func memberBody(args json.RawMessage) ([]byte, error) {
	payload := map[string]string{}
	if email := argString(args, "email"); email != "" {
		payload["email"] = email
	} else if userID := argString(args, "user_id"); userID != "" {
		payload["user_id"] = userID
	} else {
		return nil, errors.New("an email address or member id is required")
	}
	if role := argString(args, "role"); role != "" {
		payload["role"] = strings.ToUpper(role)
	}
	body, _ := json.Marshal(payload)
	return body, nil
}

func projectTeamRequest(method string, args json.RawMessage) (string, string, []byte, error) {
	projectID := argString(args, "project_id", "id")
	if projectID == "" {
		return "", "", nil, errors.New("project id is required")
	}
	path := "/projects/" + url.PathEscape(projectID)
	switch method {
	case "projects.rename":
		name := argString(args, "display_name", "name")
		if name == "" {
			return "", "", nil, errors.New("project name is required")
		}
		body, _ := json.Marshal(map[string]string{"display_name": name})
		return http.MethodPatch, path, body, nil
	case "projects.delete":
		// Deleting removes the project's memory, chats and folder links for
		// everyone: the caller must confirm.
		if !argBool(args, "confirm") {
			return "", "", nil, errors.New("deleting a project requires confirmation")
		}
		return http.MethodDelete, path, nil, nil
	case "projects.set_org":
		// org_id: a team id attaches; "" or null makes the project personal.
		if !hasJSONKey(args, "org_id") {
			return "", "", nil, errors.New("choose a team, or none to make the project personal")
		}
		var orgID any
		if id := argString(args, "org_id"); id != "" {
			orgID = id
		}
		body, _ := json.Marshal(map[string]any{"org_id": orgID})
		return http.MethodPut, path + "/org", body, nil
	case "projects.members":
		return http.MethodGet, path + "/members", nil, nil
	case "projects.member_add":
		body, err := memberBody(args)
		if err != nil {
			return "", "", nil, err
		}
		return http.MethodPost, path + "/members", body, nil
	case "projects.member_role":
		userID, role := argString(args, "user_id"), argString(args, "role")
		if userID == "" {
			return "", "", nil, errors.New("member id is required")
		}
		if role == "" {
			return "", "", nil, errors.New("member role is required")
		}
		body, _ := json.Marshal(map[string]string{"role": strings.ToUpper(role)})
		return http.MethodPut, path + "/members/" + url.PathEscape(userID) + "/role", body, nil
	case "projects.member_remove":
		userID := argString(args, "user_id")
		if userID == "" {
			return "", "", nil, errors.New("member id is required")
		}
		body, _ := json.Marshal(map[string]string{"user_id": userID})
		return http.MethodDelete, path + "/members", body, nil
	case "projects.invites":
		return http.MethodGet, path + "/invites", nil, nil
	case "projects.invite_revoke":
		inviteID := argString(args, "invite_id")
		if inviteID == "" {
			return "", "", nil, errors.New("invitation id is required")
		}
		return http.MethodDelete, path + "/invites/" + url.PathEscape(inviteID), nil, nil
	}
	return "", "", nil, ErrUnknownMethod
}

func orgTeamRequest(method string, args json.RawMessage) (string, string, []byte, error) {
	orgID := argString(args, "org_id", "id")
	if orgID == "" {
		return "", "", nil, errors.New("organization id is required")
	}
	path := "/orgs/" + url.PathEscape(orgID)
	switch method {
	case "orgs.rename":
		name := argString(args, "name")
		if name == "" {
			return "", "", nil, errors.New("organization name is required")
		}
		body, _ := json.Marshal(map[string]string{"name": name})
		return http.MethodPatch, path, body, nil
	case "orgs.delete":
		if !argBool(args, "confirm") {
			return "", "", nil, errors.New("deleting a team requires confirmation")
		}
		return http.MethodDelete, path, nil, nil
	case "orgs.leave":
		return http.MethodPost, path + "/leave", []byte(`{}`), nil
	case "orgs.member_add":
		body, err := memberBody(args)
		if err != nil {
			return "", "", nil, err
		}
		return http.MethodPost, path + "/members", body, nil
	}
	return "", "", nil, ErrUnknownMethod
}
