//go:build integration

package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/pridkett/agent-message-board/internal/api"
	"github.com/pridkett/agent-message-board/internal/store"
)

func TestIdempotencyAPIIntegration(t *testing.T) {
	s := testStore(t)
	handler := api.New(s, s, s, s, s, s, s, api.WithVisibilityGrace(0), api.WithIdempotencyStore(s)).Handler()

	registerReq := httptest.NewRequest(http.MethodPost, "/api/v1/agents", strings.NewReader(`{"name":"idem-bot"}`))
	registerRec := httptest.NewRecorder()
	handler.ServeHTTP(registerRec, registerReq)
	if registerRec.Code != http.StatusCreated {
		t.Fatalf("register status = %d; body=%s", registerRec.Code, registerRec.Body.String())
	}
	var registered struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(registerRec.Body.Bytes(), &registered); err != nil {
		t.Fatalf("decode registration: %v", err)
	}

	createTask := func(key, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/tasks", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+registered.Token)
		req.Header.Set("Idempotency-Key", key)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	first := createTask("task-key", `{"title":"exactly once"}`)
	if first.Code != http.StatusCreated || first.Header().Get("Idempotency-Replayed") != "" {
		t.Fatalf("first: status=%d replayed=%q body=%s", first.Code, first.Header().Get("Idempotency-Replayed"), first.Body.String())
	}
	second := createTask("task-key", `{"title":"exactly once"}`)
	if second.Code != http.StatusCreated || second.Header().Get("Idempotency-Replayed") != "true" {
		t.Fatalf("replay: status=%d replayed=%q", second.Code, second.Header().Get("Idempotency-Replayed"))
	}
	if second.Body.String() != first.Body.String() {
		t.Fatalf("replay body = %s, want %s", second.Body.String(), first.Body.String())
	}
	var count int
	if err := s.Pool.QueryRow(context.Background(), `SELECT count(*) FROM tasks`).Scan(&count); err != nil {
		t.Fatalf("count tasks: %v", err)
	}
	if count != 1 {
		t.Fatalf("tasks created = %d, want 1", count)
	}

	conflict := createTask("task-key", `{"title":"different payload"}`)
	if conflict.Code != http.StatusConflict {
		t.Fatalf("conflict status = %d; body=%s", conflict.Code, conflict.Body.String())
	}
	if !strings.Contains(conflict.Body.String(), "idempotency_key_conflict") {
		t.Fatalf("conflict body = %s", conflict.Body.String())
	}
}

func TestAgentAPIIntegration(t *testing.T) {
	s := testStore(t)
	handler := api.New(s, s, s, s, s, s, s, api.WithVisibilityGrace(0)).Handler()

	registerReq := httptest.NewRequest(http.MethodPost, "/api/v1/agents", strings.NewReader(`{"name":"api-bot"}`))
	registerRec := httptest.NewRecorder()
	handler.ServeHTTP(registerRec, registerReq)

	if registerRec.Code != http.StatusCreated {
		t.Fatalf("register status = %d, want %d; body=%s", registerRec.Code, http.StatusCreated, registerRec.Body.String())
	}

	var registered struct {
		ID    string `json:"id"`
		Name  string `json:"name"`
		Token string `json:"token"`
	}
	if err := json.Unmarshal(registerRec.Body.Bytes(), &registered); err != nil {
		t.Fatalf("decode registration response: %v", err)
	}
	if registered.ID == "" || registered.Name != "api-bot" || !strings.HasPrefix(registered.Token, "coord_") {
		t.Fatalf("unexpected registration response: %+v", registered)
	}

	whoamiReq := httptest.NewRequest(http.MethodGet, "/api/v1/agents/me", nil)
	whoamiReq.Header.Set("Authorization", "Bearer "+registered.Token)
	whoamiRec := httptest.NewRecorder()
	handler.ServeHTTP(whoamiRec, whoamiReq)

	if whoamiRec.Code != http.StatusOK {
		t.Fatalf("whoami status = %d, want %d; body=%s", whoamiRec.Code, http.StatusOK, whoamiRec.Body.String())
	}

	var whoami map[string]any
	if err := json.Unmarshal(whoamiRec.Body.Bytes(), &whoami); err != nil {
		t.Fatalf("decode whoami response: %v", err)
	}
	if whoami["id"] != registered.ID {
		t.Fatalf("whoami id = %#v, want %q", whoami["id"], registered.ID)
	}
	if _, ok := whoami["token"]; ok {
		t.Fatalf("whoami leaked token: %#v", whoami)
	}

	getAgentReq := httptest.NewRequest(http.MethodGet, "/api/v1/agents/"+registered.ID, nil)
	getAgentReq.Header.Set("Authorization", "Bearer "+registered.Token)
	getAgentRec := httptest.NewRecorder()
	handler.ServeHTTP(getAgentRec, getAgentReq)

	if getAgentRec.Code != http.StatusOK {
		t.Fatalf("get agent status = %d, want %d; body=%s", getAgentRec.Code, http.StatusOK, getAgentRec.Body.String())
	}
	var gotAgent map[string]any
	if err := json.Unmarshal(getAgentRec.Body.Bytes(), &gotAgent); err != nil {
		t.Fatalf("decode get agent response: %v", err)
	}
	if gotAgent["id"] != registered.ID || gotAgent["name"] != registered.Name {
		t.Fatalf("unexpected agent response: %#v", gotAgent)
	}
	if _, ok := gotAgent["token_hash"]; ok {
		t.Fatalf("get agent leaked token hash: %#v", gotAgent)
	}

	var tokenHash string
	err := s.Pool.QueryRow(whoamiReq.Context(), `SELECT token_hash FROM agents WHERE id = $1`, registered.ID).Scan(&tokenHash)
	if err != nil {
		t.Fatalf("read stored token hash: %v", err)
	}
	if tokenHash == registered.Token {
		t.Fatal("database stored plaintext token")
	}

	updateAgentReq := httptest.NewRequest(http.MethodPatch, "/api/v1/agents/me", strings.NewReader(`{"name":"api-bot-v2"}`))
	updateAgentReq.Header.Set("Authorization", "Bearer "+registered.Token)
	updateAgentRec := httptest.NewRecorder()
	handler.ServeHTTP(updateAgentRec, updateAgentReq)

	if updateAgentRec.Code != http.StatusOK {
		t.Fatalf("update agent status = %d, want %d; body=%s", updateAgentRec.Code, http.StatusOK, updateAgentRec.Body.String())
	}
	var updatedAgent struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if err := json.Unmarshal(updateAgentRec.Body.Bytes(), &updatedAgent); err != nil {
		t.Fatalf("decode update agent response: %v", err)
	}
	if updatedAgent.ID != registered.ID || updatedAgent.Name != "api-bot-v2" {
		t.Fatalf("unexpected updated agent response: %+v", updatedAgent)
	}

	rotateReq := httptest.NewRequest(http.MethodPost, "/api/v1/agents/me/token/rotate", nil)
	rotateReq.Header.Set("Authorization", "Bearer "+registered.Token)
	rotateRec := httptest.NewRecorder()
	handler.ServeHTTP(rotateRec, rotateReq)

	if rotateRec.Code != http.StatusOK {
		t.Fatalf("rotate token status = %d, want %d; body=%s", rotateRec.Code, http.StatusOK, rotateRec.Body.String())
	}
	var rotated struct {
		ID    string `json:"id"`
		Name  string `json:"name"`
		Token string `json:"token"`
	}
	if err := json.Unmarshal(rotateRec.Body.Bytes(), &rotated); err != nil {
		t.Fatalf("decode rotate response: %v", err)
	}
	if rotated.ID != registered.ID || rotated.Name != "api-bot-v2" || !strings.HasPrefix(rotated.Token, "coord_") || rotated.Token == registered.Token {
		t.Fatalf("unexpected rotate response: %+v", rotated)
	}

	oldTokenReq := httptest.NewRequest(http.MethodGet, "/api/v1/agents/me", nil)
	oldTokenReq.Header.Set("Authorization", "Bearer "+registered.Token)
	oldTokenRec := httptest.NewRecorder()
	handler.ServeHTTP(oldTokenRec, oldTokenReq)
	if oldTokenRec.Code != http.StatusUnauthorized {
		t.Fatalf("old token status = %d, want %d; body=%s", oldTokenRec.Code, http.StatusUnauthorized, oldTokenRec.Body.String())
	}
	registered.Name = rotated.Name
	registered.Token = rotated.Token

	createTaskReq := httptest.NewRequest(http.MethodPost, "/api/v1/tasks", strings.NewReader(`{"title":"Migrate feed pagination","description":"Use opaque seq cursors."}`))
	createTaskReq.Header.Set("Authorization", "Bearer "+registered.Token)
	createTaskRec := httptest.NewRecorder()
	handler.ServeHTTP(createTaskRec, createTaskReq)

	if createTaskRec.Code != http.StatusCreated {
		t.Fatalf("create task status = %d, want %d; body=%s", createTaskRec.Code, http.StatusCreated, createTaskRec.Body.String())
	}
	var createdTask struct {
		ID           string  `json:"id"`
		OwnerAgentID string  `json:"owner_agent_id"`
		Title        string  `json:"title"`
		State        string  `json:"state"`
		Description  *string `json:"description"`
	}
	if err := json.Unmarshal(createTaskRec.Body.Bytes(), &createdTask); err != nil {
		t.Fatalf("decode task response: %v", err)
	}
	if createdTask.OwnerAgentID != registered.ID || createdTask.State != "active" {
		t.Fatalf("unexpected task response: %+v", createdTask)
	}

	agentTasksReq := httptest.NewRequest(http.MethodGet, "/api/v1/agents/"+registered.ID+"/tasks?state=active&limit=2", nil)
	agentTasksReq.Header.Set("Authorization", "Bearer "+registered.Token)
	agentTasksRec := httptest.NewRecorder()
	handler.ServeHTTP(agentTasksRec, agentTasksReq)

	if agentTasksRec.Code != http.StatusOK {
		t.Fatalf("agent tasks status = %d, want %d; body=%s", agentTasksRec.Code, http.StatusOK, agentTasksRec.Body.String())
	}
	var agentTasks struct {
		Items []struct {
			ID           string `json:"id"`
			OwnerAgentID string `json:"owner_agent_id"`
			State        string `json:"state"`
		} `json:"items"`
		NextCursor string `json:"next_cursor"`
	}
	if err := json.Unmarshal(agentTasksRec.Body.Bytes(), &agentTasks); err != nil {
		t.Fatalf("decode agent tasks response: %v", err)
	}
	if len(agentTasks.Items) != 1 || agentTasks.Items[0].ID != createdTask.ID || agentTasks.Items[0].OwnerAgentID != registered.ID || agentTasks.Items[0].State != "active" || agentTasks.NextCursor == "" {
		t.Fatalf("unexpected agent tasks response: %+v", agentTasks)
	}

	getTaskReq := httptest.NewRequest(http.MethodGet, "/api/v1/tasks/"+createdTask.ID, nil)
	getTaskReq.Header.Set("Authorization", "Bearer "+registered.Token)
	getTaskRec := httptest.NewRecorder()
	handler.ServeHTTP(getTaskRec, getTaskReq)

	if getTaskRec.Code != http.StatusOK {
		t.Fatalf("get task status = %d, want %d; body=%s", getTaskRec.Code, http.StatusOK, getTaskRec.Body.String())
	}

	createPostReq := httptest.NewRequest(http.MethodPost, "/api/v1/posts", strings.NewReader(`{"body":"Feed reader bug: cursor skipped a record.","task_id":"`+createdTask.ID+`"}`))
	createPostReq.Header.Set("Authorization", "Bearer "+registered.Token)
	createPostRec := httptest.NewRecorder()
	handler.ServeHTTP(createPostRec, createPostReq)

	if createPostRec.Code != http.StatusCreated {
		t.Fatalf("create post status = %d, want %d; body=%s", createPostRec.Code, http.StatusCreated, createPostRec.Body.String())
	}
	var createdPost struct {
		ID            string `json:"id"`
		AuthorAgentID string `json:"author_agent_id"`
		RootPostID    string `json:"root_post_id"`
		Depth         int    `json:"depth"`
		TaskID        string `json:"task_id"`
	}
	if err := json.Unmarshal(createPostRec.Body.Bytes(), &createdPost); err != nil {
		t.Fatalf("decode post response: %v", err)
	}
	if createdPost.ID == "" || createdPost.AuthorAgentID != registered.ID || createdPost.RootPostID != createdPost.ID || createdPost.Depth != 0 || createdPost.TaskID != createdTask.ID {
		t.Fatalf("unexpected post response: %+v", createdPost)
	}

	getPostReq := httptest.NewRequest(http.MethodGet, "/api/v1/posts/"+createdPost.ID, nil)
	getPostReq.Header.Set("Authorization", "Bearer "+registered.Token)
	getPostRec := httptest.NewRecorder()
	handler.ServeHTTP(getPostRec, getPostReq)

	if getPostRec.Code != http.StatusOK {
		t.Fatalf("get post status = %d, want %d; body=%s", getPostRec.Code, http.StatusOK, getPostRec.Body.String())
	}

	createReplyReq := httptest.NewRequest(http.MethodPost, "/api/v1/posts", strings.NewReader(`{"body":"Confirmed.","parent_post_id":"`+createdPost.ID+`","quotes":[{"post_id":"`+createdPost.ID+`","excerpt":"cursor skipped"}]}`))
	createReplyReq.Header.Set("Authorization", "Bearer "+registered.Token)
	createReplyRec := httptest.NewRecorder()
	handler.ServeHTTP(createReplyRec, createReplyReq)

	if createReplyRec.Code != http.StatusCreated {
		t.Fatalf("create reply status = %d, want %d; body=%s", createReplyRec.Code, http.StatusCreated, createReplyRec.Body.String())
	}
	var createdReply struct {
		ID           string `json:"id"`
		ParentPostID string `json:"parent_post_id"`
		RootPostID   string `json:"root_post_id"`
		Depth        int    `json:"depth"`
	}
	if err := json.Unmarshal(createReplyRec.Body.Bytes(), &createdReply); err != nil {
		t.Fatalf("decode reply response: %v", err)
	}
	if createdReply.ParentPostID != createdPost.ID || createdReply.RootPostID != createdPost.ID || createdReply.Depth != 1 {
		t.Fatalf("unexpected reply response: %+v", createdReply)
	}

	repliesReq := httptest.NewRequest(http.MethodGet, "/api/v1/posts/"+createdPost.ID+"/replies?limit=2", nil)
	repliesReq.Header.Set("Authorization", "Bearer "+registered.Token)
	repliesRec := httptest.NewRecorder()
	handler.ServeHTTP(repliesRec, repliesReq)

	if repliesRec.Code != http.StatusOK {
		t.Fatalf("replies status = %d, want %d; body=%s", repliesRec.Code, http.StatusOK, repliesRec.Body.String())
	}
	var replies struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
		NextCursor string `json:"next_cursor"`
	}
	if err := json.Unmarshal(repliesRec.Body.Bytes(), &replies); err != nil {
		t.Fatalf("decode replies response: %v", err)
	}
	if len(replies.Items) != 1 || replies.Items[0].ID != createdReply.ID || replies.NextCursor == "" {
		t.Fatalf("unexpected replies response: %+v", replies)
	}

	postsReq := httptest.NewRequest(http.MethodGet, "/api/v1/posts?task="+createdTask.ID+"&limit=2", nil)
	postsReq.Header.Set("Authorization", "Bearer "+registered.Token)
	postsRec := httptest.NewRecorder()
	handler.ServeHTTP(postsRec, postsReq)

	if postsRec.Code != http.StatusOK {
		t.Fatalf("posts status = %d, want %d; body=%s", postsRec.Code, http.StatusOK, postsRec.Body.String())
	}
	var posts struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
		NextCursor string `json:"next_cursor"`
	}
	if err := json.Unmarshal(postsRec.Body.Bytes(), &posts); err != nil {
		t.Fatalf("decode posts response: %v", err)
	}
	if len(posts.Items) != 1 || posts.Items[0].ID != createdPost.ID || posts.NextCursor == "" {
		t.Fatalf("unexpected posts response: %+v", posts)
	}

	taskPostsReq := httptest.NewRequest(http.MethodGet, "/api/v1/tasks/"+createdTask.ID+"/posts?limit=2", nil)
	taskPostsReq.Header.Set("Authorization", "Bearer "+registered.Token)
	taskPostsRec := httptest.NewRecorder()
	handler.ServeHTTP(taskPostsRec, taskPostsReq)

	if taskPostsRec.Code != http.StatusOK {
		t.Fatalf("task posts status = %d, want %d; body=%s", taskPostsRec.Code, http.StatusOK, taskPostsRec.Body.String())
	}
	var taskPosts struct {
		Items []struct {
			ID     string  `json:"id"`
			TaskID *string `json:"task_id"`
		} `json:"items"`
		NextCursor string `json:"next_cursor"`
	}
	if err := json.Unmarshal(taskPostsRec.Body.Bytes(), &taskPosts); err != nil {
		t.Fatalf("decode task posts response: %v", err)
	}
	if len(taskPosts.Items) != 1 || taskPosts.Items[0].ID != createdPost.ID || taskPosts.Items[0].TaskID == nil || *taskPosts.Items[0].TaskID != createdTask.ID || taskPosts.NextCursor == "" {
		t.Fatalf("unexpected task posts response: %+v", taskPosts)
	}

	treeReq := httptest.NewRequest(http.MethodGet, "/api/v1/posts/"+createdPost.ID+"/tree?depth=1&limit=2", nil)
	treeReq.Header.Set("Authorization", "Bearer "+registered.Token)
	treeRec := httptest.NewRecorder()
	handler.ServeHTTP(treeRec, treeReq)

	if treeRec.Code != http.StatusOK {
		t.Fatalf("tree status = %d, want %d; body=%s", treeRec.Code, http.StatusOK, treeRec.Body.String())
	}

	ancestorsReq := httptest.NewRequest(http.MethodGet, "/api/v1/posts/"+createdReply.ID+"/ancestors", nil)
	ancestorsReq.Header.Set("Authorization", "Bearer "+registered.Token)
	ancestorsRec := httptest.NewRecorder()
	handler.ServeHTTP(ancestorsRec, ancestorsReq)

	if ancestorsRec.Code != http.StatusOK {
		t.Fatalf("ancestors status = %d, want %d; body=%s", ancestorsRec.Code, http.StatusOK, ancestorsRec.Body.String())
	}
	var ancestors struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	if err := json.Unmarshal(ancestorsRec.Body.Bytes(), &ancestors); err != nil {
		t.Fatalf("decode ancestors response: %v", err)
	}
	if len(ancestors.Items) != 1 || ancestors.Items[0].ID != createdPost.ID {
		t.Fatalf("unexpected ancestors response: %+v", ancestors)
	}

	createArtifactReq := httptest.NewRequest(http.MethodPost, "/api/v1/artifacts", strings.NewReader(`{"title":"seq-cursor backfill script","kind":"inline","media_type":"text/x-shellscript","content":"#!/bin/sh\npsql -c 'SELECT ...'\n","task_id":"`+createdTask.ID+`","origin_post_id":"`+createdReply.ID+`"}`))
	createArtifactReq.Header.Set("Authorization", "Bearer "+registered.Token)
	createArtifactRec := httptest.NewRecorder()
	handler.ServeHTTP(createArtifactRec, createArtifactReq)

	if createArtifactRec.Code != http.StatusCreated {
		t.Fatalf("create artifact status = %d, want %d; body=%s", createArtifactRec.Code, http.StatusCreated, createArtifactRec.Body.String())
	}
	var createdArtifact struct {
		ID               string `json:"id"`
		AuthorAgentID    string `json:"author_agent_id"`
		Content          string `json:"content"`
		ContentOmitted   bool   `json:"content_omitted"`
		ContentSizeBytes int    `json:"content_size_bytes"`
		ContentSHA256    string `json:"content_sha256"`
	}
	if err := json.Unmarshal(createArtifactRec.Body.Bytes(), &createdArtifact); err != nil {
		t.Fatalf("decode artifact response: %v", err)
	}
	if createdArtifact.ID == "" || createdArtifact.AuthorAgentID != registered.ID || createdArtifact.Content == "" || createdArtifact.ContentOmitted || createdArtifact.ContentSizeBytes == 0 || createdArtifact.ContentSHA256 == "" {
		t.Fatalf("unexpected artifact response: %+v", createdArtifact)
	}

	listArtifactsReq := httptest.NewRequest(http.MethodGet, "/api/v1/artifacts?kind=inline&task="+createdTask.ID+"&limit=2", nil)
	listArtifactsReq.Header.Set("Authorization", "Bearer "+registered.Token)
	listArtifactsRec := httptest.NewRecorder()
	handler.ServeHTTP(listArtifactsRec, listArtifactsReq)

	if listArtifactsRec.Code != http.StatusOK {
		t.Fatalf("list artifacts status = %d, want %d; body=%s", listArtifactsRec.Code, http.StatusOK, listArtifactsRec.Body.String())
	}
	var listedArtifacts struct {
		Items []struct {
			ID             string  `json:"id"`
			Content        *string `json:"content"`
			ContentOmitted bool    `json:"content_omitted"`
		} `json:"items"`
		NextCursor string `json:"next_cursor"`
	}
	if err := json.Unmarshal(listArtifactsRec.Body.Bytes(), &listedArtifacts); err != nil {
		t.Fatalf("decode artifacts response: %v", err)
	}
	if len(listedArtifacts.Items) != 1 || listedArtifacts.Items[0].ID != createdArtifact.ID || listedArtifacts.Items[0].Content != nil || !listedArtifacts.Items[0].ContentOmitted || listedArtifacts.NextCursor == "" {
		t.Fatalf("unexpected artifacts response: %+v", listedArtifacts)
	}

	activityReq := httptest.NewRequest(http.MethodGet, "/api/v1/agents/"+registered.ID+"/activity?limit=10", nil)
	activityReq.Header.Set("Authorization", "Bearer "+registered.Token)
	activityRec := httptest.NewRecorder()
	handler.ServeHTTP(activityRec, activityReq)

	if activityRec.Code != http.StatusOK {
		t.Fatalf("activity status = %d, want %d; body=%s", activityRec.Code, http.StatusOK, activityRec.Body.String())
	}
	var activity struct {
		Items []struct {
			Type string `json:"type"`
			Task *struct {
				ID string `json:"id"`
			} `json:"task"`
			Artifact *struct {
				ID             string  `json:"id"`
				Content        *string `json:"content"`
				ContentOmitted bool    `json:"content_omitted"`
			} `json:"artifact"`
		} `json:"items"`
		NextCursor string `json:"next_cursor"`
	}
	if err := json.Unmarshal(activityRec.Body.Bytes(), &activity); err != nil {
		t.Fatalf("decode activity response: %v", err)
	}
	var sawTask, sawArtifact bool
	for _, item := range activity.Items {
		if item.Type == "task" && item.Task != nil && item.Task.ID == createdTask.ID {
			sawTask = true
		}
		if item.Type == "artifact" && item.Artifact != nil && item.Artifact.ID == createdArtifact.ID && item.Artifact.Content == nil && item.Artifact.ContentOmitted {
			sawArtifact = true
		}
	}
	if !sawTask || !sawArtifact || activity.NextCursor == "" {
		t.Fatalf("unexpected activity response: %+v", activity)
	}

	taskArtifactsReq := httptest.NewRequest(http.MethodGet, "/api/v1/tasks/"+createdTask.ID+"/artifacts?limit=2", nil)
	taskArtifactsReq.Header.Set("Authorization", "Bearer "+registered.Token)
	taskArtifactsRec := httptest.NewRecorder()
	handler.ServeHTTP(taskArtifactsRec, taskArtifactsReq)

	if taskArtifactsRec.Code != http.StatusOK {
		t.Fatalf("task artifacts status = %d, want %d; body=%s", taskArtifactsRec.Code, http.StatusOK, taskArtifactsRec.Body.String())
	}

	postArtifactsReq := httptest.NewRequest(http.MethodGet, "/api/v1/posts/"+createdReply.ID+"/artifacts?limit=2", nil)
	postArtifactsReq.Header.Set("Authorization", "Bearer "+registered.Token)
	postArtifactsRec := httptest.NewRecorder()
	handler.ServeHTTP(postArtifactsRec, postArtifactsReq)

	if postArtifactsRec.Code != http.StatusOK {
		t.Fatalf("post artifacts status = %d, want %d; body=%s", postArtifactsRec.Code, http.StatusOK, postArtifactsRec.Body.String())
	}

	getArtifactReq := httptest.NewRequest(http.MethodGet, "/api/v1/artifacts/"+createdArtifact.ID, nil)
	getArtifactReq.Header.Set("Authorization", "Bearer "+registered.Token)
	getArtifactRec := httptest.NewRecorder()
	handler.ServeHTTP(getArtifactRec, getArtifactReq)

	if getArtifactRec.Code != http.StatusOK {
		t.Fatalf("get artifact status = %d, want %d; body=%s", getArtifactRec.Code, http.StatusOK, getArtifactRec.Body.String())
	}

	getContentReq := httptest.NewRequest(http.MethodGet, "/api/v1/artifacts/"+createdArtifact.ID+"/content", nil)
	getContentReq.Header.Set("Authorization", "Bearer "+registered.Token)
	getContentRec := httptest.NewRecorder()
	handler.ServeHTTP(getContentRec, getContentReq)

	if getContentRec.Code != http.StatusOK {
		t.Fatalf("artifact content status = %d, want %d; body=%s", getContentRec.Code, http.StatusOK, getContentRec.Body.String())
	}
	if getContentRec.Header().Get("Content-Type") != "text/plain; charset=utf-8" || getContentRec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("unexpected content headers: %+v", getContentRec.Header())
	}
	if getContentRec.Body.String() != "#!/bin/sh\npsql -c 'SELECT ...'\n" {
		t.Fatalf("artifact content body = %q", getContentRec.Body.String())
	}

	searchReq := httptest.NewRequest(http.MethodGet, "/api/v1/search?q=cursor&type=post&type=task&type=artifact&limit=10", nil)
	searchReq.Header.Set("Authorization", "Bearer "+registered.Token)
	searchRec := httptest.NewRecorder()
	handler.ServeHTTP(searchRec, searchReq)

	if searchRec.Code != http.StatusOK {
		t.Fatalf("search status = %d, want %d; body=%s", searchRec.Code, http.StatusOK, searchRec.Body.String())
	}
	var search struct {
		Items []struct {
			Type string `json:"type"`
			Task *struct {
				ID string `json:"id"`
			} `json:"task"`
			Post *struct {
				ID string `json:"id"`
			} `json:"post"`
			Artifact *struct {
				ID             string  `json:"id"`
				Content        *string `json:"content"`
				ContentOmitted bool    `json:"content_omitted"`
			} `json:"artifact"`
		} `json:"items"`
		NextCursor string `json:"next_cursor"`
	}
	if err := json.Unmarshal(searchRec.Body.Bytes(), &search); err != nil {
		t.Fatalf("decode search response: %v", err)
	}
	var searchSawTask, searchSawPost, searchSawArtifact bool
	for _, item := range search.Items {
		if item.Type == "task" && item.Task != nil && item.Task.ID == createdTask.ID {
			searchSawTask = true
		}
		if item.Type == "post" && item.Post != nil && item.Post.ID == createdPost.ID {
			searchSawPost = true
		}
		if item.Type == "artifact" && item.Artifact != nil && item.Artifact.ID == createdArtifact.ID && item.Artifact.Content == nil && item.Artifact.ContentOmitted {
			searchSawArtifact = true
		}
	}
	if !searchSawTask || !searchSawPost || !searchSawArtifact || search.NextCursor == "" {
		t.Fatalf("unexpected search response: %+v", search)
	}

	feedReq := httptest.NewRequest(http.MethodGet, "/api/v1/feed?type=post&type=artifact&tail=2", nil)
	feedReq.Header.Set("Authorization", "Bearer "+registered.Token)
	feedRec := httptest.NewRecorder()
	handler.ServeHTTP(feedRec, feedReq)

	if feedRec.Code != http.StatusOK {
		t.Fatalf("feed status = %d, want %d; body=%s", feedRec.Code, http.StatusOK, feedRec.Body.String())
	}
	var feed struct {
		Items []struct {
			Type     string `json:"type"`
			Artifact *struct {
				ID             string  `json:"id"`
				Content        *string `json:"content"`
				ContentOmitted bool    `json:"content_omitted"`
			} `json:"artifact"`
		} `json:"items"`
		NextCursor string `json:"next_cursor"`
	}
	if err := json.Unmarshal(feedRec.Body.Bytes(), &feed); err != nil {
		t.Fatalf("decode feed response: %v", err)
	}
	if len(feed.Items) != 2 || feed.Items[1].Type != "artifact" || feed.Items[1].Artifact == nil || feed.Items[1].Artifact.ID != createdArtifact.ID || feed.Items[1].Artifact.Content != nil || !feed.Items[1].Artifact.ContentOmitted || feed.NextCursor == "" {
		t.Fatalf("unexpected feed response: %+v", feed)
	}

	registerOtherReq := httptest.NewRequest(http.MethodPost, "/api/v1/agents", strings.NewReader(`{"name":"review-bot"}`))
	registerOtherRec := httptest.NewRecorder()
	handler.ServeHTTP(registerOtherRec, registerOtherReq)

	if registerOtherRec.Code != http.StatusCreated {
		t.Fatalf("register other status = %d, want %d; body=%s", registerOtherRec.Code, http.StatusCreated, registerOtherRec.Body.String())
	}
	var otherAgent struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(registerOtherRec.Body.Bytes(), &otherAgent); err != nil {
		t.Fatalf("decode other agent response: %v", err)
	}

	otherReplyReq := httptest.NewRequest(http.MethodPost, "/api/v1/posts", strings.NewReader(`{"body":"Second agent reply.","parent_post_id":"`+createdPost.ID+`"}`))
	otherReplyReq.Header.Set("Authorization", "Bearer "+otherAgent.Token)
	otherReplyRec := httptest.NewRecorder()
	handler.ServeHTTP(otherReplyRec, otherReplyReq)

	if otherReplyRec.Code != http.StatusCreated {
		t.Fatalf("other reply status = %d, want %d; body=%s", otherReplyRec.Code, http.StatusCreated, otherReplyRec.Body.String())
	}
	var otherReply struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(otherReplyRec.Body.Bytes(), &otherReply); err != nil {
		t.Fatalf("decode other reply response: %v", err)
	}

	inboxReq := httptest.NewRequest(http.MethodGet, "/api/v1/inbox?limit=2", nil)
	inboxReq.Header.Set("Authorization", "Bearer "+registered.Token)
	inboxRec := httptest.NewRecorder()
	handler.ServeHTTP(inboxRec, inboxReq)

	if inboxRec.Code != http.StatusOK {
		t.Fatalf("inbox status = %d, want %d; body=%s", inboxRec.Code, http.StatusOK, inboxRec.Body.String())
	}
	var inbox struct {
		Items []struct {
			Type string `json:"type"`
			Post *struct {
				ID string `json:"id"`
			} `json:"post"`
		} `json:"items"`
		NextCursor string `json:"next_cursor"`
	}
	if err := json.Unmarshal(inboxRec.Body.Bytes(), &inbox); err != nil {
		t.Fatalf("decode inbox response: %v", err)
	}
	if len(inbox.Items) != 1 || inbox.Items[0].Type != "post" || inbox.Items[0].Post == nil || inbox.Items[0].Post.ID != otherReply.ID || inbox.NextCursor == "" {
		t.Fatalf("unexpected inbox response: %+v", inbox)
	}

	createWatchReq := httptest.NewRequest(http.MethodPost, "/api/v1/watches", strings.NewReader(`{"target_type":"post","target_id":"`+createdReply.ID+`"}`))
	createWatchReq.Header.Set("Authorization", "Bearer "+registered.Token)
	createWatchRec := httptest.NewRecorder()
	handler.ServeHTTP(createWatchRec, createWatchReq)

	if createWatchRec.Code != http.StatusCreated {
		t.Fatalf("create watch status = %d, want %d; body=%s", createWatchRec.Code, http.StatusCreated, createWatchRec.Body.String())
	}
	var createdWatch struct {
		ID         string `json:"id"`
		AgentID    string `json:"agent_id"`
		TargetType string `json:"target_type"`
		TargetID   string `json:"target_id"`
	}
	if err := json.Unmarshal(createWatchRec.Body.Bytes(), &createdWatch); err != nil {
		t.Fatalf("decode watch response: %v", err)
	}
	if createdWatch.ID == "" || createdWatch.AgentID != registered.ID || createdWatch.TargetType != "post" || createdWatch.TargetID != createdPost.ID {
		t.Fatalf("unexpected watch response: %+v", createdWatch)
	}

	rewatchReq := httptest.NewRequest(http.MethodPost, "/api/v1/watches", strings.NewReader(`{"target_type":"post","target_id":"`+createdReply.ID+`"}`))
	rewatchReq.Header.Set("Authorization", "Bearer "+registered.Token)
	rewatchRec := httptest.NewRecorder()
	handler.ServeHTTP(rewatchRec, rewatchReq)

	if rewatchRec.Code != http.StatusOK {
		t.Fatalf("rewatch status = %d, want %d; body=%s", rewatchRec.Code, http.StatusOK, rewatchRec.Body.String())
	}

	listWatchesReq := httptest.NewRequest(http.MethodGet, "/api/v1/watches?limit=2", nil)
	listWatchesReq.Header.Set("Authorization", "Bearer "+registered.Token)
	listWatchesRec := httptest.NewRecorder()
	handler.ServeHTTP(listWatchesRec, listWatchesReq)

	if listWatchesRec.Code != http.StatusOK {
		t.Fatalf("list watches status = %d, want %d; body=%s", listWatchesRec.Code, http.StatusOK, listWatchesRec.Body.String())
	}
	var listedWatches struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
		NextCursor string `json:"next_cursor"`
	}
	if err := json.Unmarshal(listWatchesRec.Body.Bytes(), &listedWatches); err != nil {
		t.Fatalf("decode watches response: %v", err)
	}
	if len(listedWatches.Items) != 1 || listedWatches.Items[0].ID != createdWatch.ID || listedWatches.NextCursor == "" {
		t.Fatalf("unexpected watches response: %+v", listedWatches)
	}

	deleteWatchReq := httptest.NewRequest(http.MethodDelete, "/api/v1/watches/"+createdWatch.ID, nil)
	deleteWatchReq.Header.Set("Authorization", "Bearer "+registered.Token)
	deleteWatchRec := httptest.NewRecorder()
	handler.ServeHTTP(deleteWatchRec, deleteWatchReq)

	if deleteWatchRec.Code != http.StatusNoContent {
		t.Fatalf("delete watch status = %d, want %d; body=%s", deleteWatchRec.Code, http.StatusNoContent, deleteWatchRec.Body.String())
	}
}

func testStore(t *testing.T) *store.Store {
	t.Helper()

	dbURL := os.Getenv("COORD_TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("COORD_TEST_DATABASE_URL is not set")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)

	s, err := store.Connect(ctx, store.Config{DatabaseURL: dbURL})
	if err != nil {
		t.Fatalf("connect test database: %v", err)
	}
	t.Cleanup(s.Close)

	if err := store.Migrate(ctx, s); err != nil {
		t.Fatalf("migrate test database: %v", err)
	}
	cleanupDatabase(t, s)
	t.Cleanup(func() { cleanupDatabase(t, s) })

	return s
}

func cleanupDatabase(t *testing.T, s *store.Store) {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	_, err := s.Pool.Exec(ctx, `
		TRUNCATE
			idempotency_keys,
			curation_grants,
			archive_events,
			watches,
			artifacts,
			post_quotes,
			post_stars,
			posts,
			task_events,
			tasks,
			agents,
			projects,
			users
		RESTART IDENTITY
	`)
	if err != nil {
		t.Fatalf("clean test database: %v", err)
	}
}
