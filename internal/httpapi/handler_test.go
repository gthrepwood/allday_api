package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"api_collection/internal/auth"
	"api_collection/internal/datastore"
	"golang.org/x/crypto/bcrypt"

	"github.com/gorilla/websocket"
)

func TestDocumentationEndpoints(t *testing.T) {
	handler := newTestHandler(t)

	specResponse := httptest.NewRecorder()
	handler.ServeHTTP(specResponse, httptest.NewRequest(http.MethodGet, "/openapi.json", nil))
	if specResponse.Code != http.StatusOK {
		t.Fatalf("GET /openapi.json status = %d, want 200", specResponse.Code)
	}
	var spec struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal(specResponse.Body.Bytes(), &spec); err != nil {
		t.Fatalf("decode OpenAPI document: %v", err)
	}
	if _, ok := spec.Paths["/time"]["get"]; !ok {
		t.Fatal("OpenAPI document does not describe GET /time")
	}
	var timeDoc struct {
		Security []json.RawMessage `json:"security"`
	}
	if err := json.Unmarshal(spec.Paths["/time"]["get"], &timeDoc); err != nil {
		t.Fatalf("decode GET /time security: %v", err)
	}
	if len(timeDoc.Security) != 0 {
		t.Fatal("OpenAPI document marks GET /time as authenticated")
	}
	if _, ok := spec.Paths["/login"]["post"]; !ok {
		t.Fatal("OpenAPI document does not describe POST /login")
	}
	if _, ok := spec.Paths["/whoami"]["get"]; !ok {
		t.Fatal("OpenAPI document does not describe GET /whoami")
	}
	if _, ok := spec.Paths["/newuser"]["post"]; !ok {
		t.Fatal("OpenAPI document does not describe POST /newuser")
	}
	if _, ok := spec.Paths["/addkey"]["post"]; !ok {
		t.Fatal("OpenAPI document does not describe POST /addkey")
	}
	if _, ok := spec.Paths["/delete"]["delete"]; !ok {
		t.Fatal("OpenAPI document does not describe DELETE /delete")
	}
	if _, ok := spec.Paths["/get"]["get"]; !ok {
		t.Fatal("OpenAPI document does not describe GET /get")
	}
	if _, ok := spec.Paths["/getdatastore"]["get"]; !ok {
		t.Fatal("OpenAPI document does not describe GET /getdatastore")
	}
	if _, ok := spec.Paths["/getdefaults"]["get"]; !ok {
		t.Fatal("OpenAPI document does not describe GET /getdefaults")
	}
	if _, ok := spec.Paths["/setupdatastore"]["post"]; !ok {
		t.Fatal("OpenAPI document does not describe POST /setupdatastore")
	}
	if _, ok := spec.Paths["/setupdatastore"]["get"]; !ok {
		t.Fatal("OpenAPI document does not describe GET /setupdatastore")
	}
	if _, ok := spec.Paths["/keysindatastore"]["get"]; !ok {
		t.Fatal("OpenAPI document does not describe GET /keysindatastore")
	}
	if _, ok := spec.Paths["/settings"]["get"]; !ok {
		t.Fatal("OpenAPI document does not describe GET /settings")
	}
	if _, ok := spec.Paths["/settings"]["post"]; !ok {
		t.Fatal("OpenAPI document does not describe POST /settings")
	}
	var newUserDoc struct {
		RequestBody struct {
			Content struct {
				JSON struct {
					Schema struct {
						Required   []string                   `json:"required"`
						Properties map[string]json.RawMessage `json:"properties"`
					} `json:"schema"`
				} `json:"application/json"`
			} `json:"content"`
		} `json:"requestBody"`
	}
	if err := json.Unmarshal(spec.Paths["/newuser"]["post"], &newUserDoc); err != nil {
		t.Fatalf("decode POST /newuser schema: %v", err)
	}
	requiredFields := make(map[string]bool)
	for _, field := range newUserDoc.RequestBody.Content.JSON.Schema.Required {
		requiredFields[field] = true
	}
	if len(requiredFields) != 3 || !requiredFields["token"] || !requiredFields["username"] || !requiredFields["password"] {
		t.Fatalf("POST /newuser required fields = %v, want token, username, password",
			newUserDoc.RequestBody.Content.JSON.Schema.Required)
	}
	if _, ok := newUserDoc.RequestBody.Content.JSON.Schema.Properties["confirm_password"]; ok {
		t.Fatal("POST /newuser schema still includes confirm_password")
	}

	docsResponse := httptest.NewRecorder()
	handler.ServeHTTP(docsResponse, httptest.NewRequest(http.MethodGet, "/docs", nil))
	if docsResponse.Code != http.StatusOK {
		t.Fatalf("GET /docs status = %d, want 200", docsResponse.Code)
	}
	if !strings.Contains(docsResponse.Body.String(), `url: "/openapi.json"`) {
		t.Fatal("Swagger UI page does not load /openapi.json")
	}
}

func TestGetDefaultsEndpoint(t *testing.T) {
	handler := newTestHandler(t)

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/getdefaults?topic=todo", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("GET /getdefaults status = %d, want 200: %s", response.Code, response.Body.String())
	}
	if got := response.Header().Get("Content-Type"); got != "application/json; charset=utf-8" {
		t.Errorf("Content-Type = %q, want application/json; charset=utf-8", got)
	}
	var body struct {
		HU struct {
			TodoCategories []json.RawMessage `json:"todo_categories"`
		} `json:"hu"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode defaults response: %v", err)
	}
	if len(body.HU.TodoCategories) == 0 {
		t.Fatal("GET /getdefaults did not return the todo common defaults")
	}

	for _, path := range []string{"/getdefaults", "/getdefaults?topic=", "/getdefaults?topic=..", "/getdefaults?topic=todo%2F..%2F..%2Fsecrets"} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		if response.Code != http.StatusBadRequest {
			t.Errorf("GET %s status = %d, want 400", path, response.Code)
		}
	}

	missing := httptest.NewRecorder()
	handler.ServeHTTP(missing, httptest.NewRequest(http.MethodGet, "/getdefaults?topic=unknown", nil))
	if missing.Code != http.StatusNotFound {
		t.Errorf("GET /getdefaults for unknown topic status = %d, want 404", missing.Code)
	}
}

func TestNewUserCreatesAccount(t *testing.T) {
	handler := newTestHandler(t)
	request := httptest.NewRequest(http.MethodPost, "/newuser", strings.NewReader(
		`{"token":"local-admin-token","username":"bob","password":"new-secret"}`,
	))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusCreated {
		t.Fatalf("POST /newuser status = %d, want 201: %s", response.Code, response.Body.String())
	}
	duplicate := httptest.NewRecorder()
	handler.ServeHTTP(duplicate, httptest.NewRequest(http.MethodPost, "/newuser", strings.NewReader(
		`{"token":"local-admin-token","username":"bob","password":"new-secret"}`,
	)))
	if duplicate.Code != http.StatusConflict {
		t.Fatalf("POST /newuser for existing account status = %d, want 409", duplicate.Code)
	}

	login := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(
		`{"loginname":"bob","password":"new-secret"}`,
	))
	loginResponse := httptest.NewRecorder()
	handler.ServeHTTP(loginResponse, login)
	if loginResponse.Code != http.StatusOK {
		t.Fatalf("POST /login for newly created user status = %d, want 200: %s", loginResponse.Code, loginResponse.Body.String())
	}
}

func TestNewUserRejectsInvalidRequests(t *testing.T) {
	handler := newTestHandler(t)
	tests := []struct {
		name   string
		body   string
		status int
	}{
		{"wrong token", `{"token":"wrong","username":"bob","password":"secret"}`, http.StatusUnauthorized},
		{"missing password", `{"token":"local-admin-token","username":"bob"}`, http.StatusBadRequest},
		{"unknown field", `{"token":"local-admin-token","username":"bob","password":"secret","extra":true}`, http.StatusBadRequest},
		{"multiple objects", `{"token":"local-admin-token","username":"bob","password":"secret"} {}`, http.StatusBadRequest},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "/newuser", strings.NewReader(test.body))
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != test.status {
				t.Fatalf("status = %d, want %d", response.Code, test.status)
			}
		})
	}
}

func TestLoginAndAuthenticatedEndpoints(t *testing.T) {
	handler := newTestHandler(t)

	unauthenticated := httptest.NewRecorder()
	handler.ServeHTTP(unauthenticated, httptest.NewRequest(http.MethodGet, "/whoami", nil))
	if unauthenticated.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated GET /whoami status = %d, want 401", unauthenticated.Code)
	}
	if unauthenticated.Header().Get("WWW-Authenticate") != "Bearer" {
		t.Fatal("unauthenticated response is missing Bearer challenge")
	}

	loginRequest := httptest.NewRequest(http.MethodPost, "/login", bytes.NewBufferString(`{"loginname":"alice","password":"secret"}`))
	loginResponse := httptest.NewRecorder()
	handler.ServeHTTP(loginResponse, loginRequest)
	if loginResponse.Code != http.StatusOK {
		t.Fatalf("POST /login status = %d, want 200: %s", loginResponse.Code, loginResponse.Body.String())
	}
	var loginBody struct {
		AccessToken string `json:"AccesToken"`
	}
	if err := json.Unmarshal(loginResponse.Body.Bytes(), &loginBody); err != nil {
		t.Fatal(err)
	}
	if loginBody.AccessToken == "" {
		t.Fatal("POST /login returned an empty AccesToken")
	}

	whoamiRequest := httptest.NewRequest(http.MethodGet, "/whoami", nil)
	whoamiRequest.Header.Set("AccesToken", loginBody.AccessToken)
	whoamiResponse := httptest.NewRecorder()
	handler.ServeHTTP(whoamiResponse, whoamiRequest)
	if whoamiResponse.Code != http.StatusOK {
		t.Fatalf("authenticated GET /whoami status = %d, want 200", whoamiResponse.Code)
	}
	var whoamiBody struct {
		LoginName string `json:"loginname"`
	}
	if err := json.Unmarshal(whoamiResponse.Body.Bytes(), &whoamiBody); err != nil {
		t.Fatal(err)
	}
	if whoamiBody.LoginName != "alice" {
		t.Fatalf("GET /whoami loginname = %q, want alice", whoamiBody.LoginName)
	}

	timeRequest := httptest.NewRequest(http.MethodGet, "/time", nil)
	timeResponse := httptest.NewRecorder()
	handler.ServeHTTP(timeResponse, timeRequest)
	if timeResponse.Code != http.StatusOK {
		t.Fatalf("unauthenticated GET /time status = %d, want 200", timeResponse.Code)
	}

	invalidLogin := httptest.NewRequest(http.MethodPost, "/login", bytes.NewBufferString(`{"loginname":"alice","password":"wrong"}`))
	invalidLoginResponse := httptest.NewRecorder()
	handler.ServeHTTP(invalidLoginResponse, invalidLogin)
	if invalidLoginResponse.Code != http.StatusUnauthorized {
		t.Fatalf("invalid POST /login status = %d, want 401", invalidLoginResponse.Code)
	}

	for _, path := range []string{"/whoami"} {
		request := httptest.NewRequest(http.MethodGet, path, nil)
		request.Header.Set("Authorization", "Bearer invalid-token")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusUnauthorized {
			t.Errorf("GET %s with invalid token status = %d, want 401", path, response.Code)
		}
	}
}

func TestEndpointMethodsAndUnknownPath(t *testing.T) {
	handler := newTestHandler(t)
	tests := []struct {
		method string
		path   string
		status int
		allow  string
	}{
		{http.MethodPost, "/time", http.StatusMethodNotAllowed, http.MethodGet},
		{http.MethodGet, "/login", http.StatusMethodNotAllowed, http.MethodPost},
		{http.MethodPost, "/whoami", http.StatusMethodNotAllowed, http.MethodGet},
		{http.MethodGet, "/newuser", http.StatusMethodNotAllowed, http.MethodPost},
		{http.MethodPost, "/docs", http.StatusMethodNotAllowed, http.MethodGet},
		{http.MethodPost, "/openapi.json", http.StatusMethodNotAllowed, http.MethodGet},
		{http.MethodPost, "/getdefaults", http.StatusMethodNotAllowed, "GET, HEAD"},
		{http.MethodPost, "/addkey", http.StatusUnauthorized, ""},
		{http.MethodGet, "/addkey", http.StatusMethodNotAllowed, http.MethodPost},
		{http.MethodGet, "/delete", http.StatusMethodNotAllowed, http.MethodDelete},
		{http.MethodPost, "/delete", http.StatusMethodNotAllowed, http.MethodDelete},
		{http.MethodPost, "/get", http.StatusMethodNotAllowed, http.MethodGet},
		{http.MethodPost, "/getdatastore", http.StatusMethodNotAllowed, http.MethodGet},
		{http.MethodGet, "/getdatastore?datastore=", http.StatusUnauthorized, ""},
		{http.MethodGet, "/missing", http.StatusNotFound, ""},
	}
	for _, test := range tests {
		t.Run(test.method+" "+test.path, func(t *testing.T) {
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, httptest.NewRequest(test.method, test.path, nil))
			if response.Code != test.status {
				t.Fatalf("status = %d, want %d", response.Code, test.status)
			}
			if test.allow != "" && response.Header().Get("Allow") != test.allow {
				t.Errorf("Allow = %q, want %q", response.Header().Get("Allow"), test.allow)
			}
		})
	}
}

func TestDatastoreEndpointsRequireAuthentication(t *testing.T) {
	handler := newTestHandler(t)

	addKey := httptest.NewRequest(http.MethodPost, "/addkey", strings.NewReader(`{"datastore":"app","key":"color","value":"blue"}`))
	addKeyResponse := httptest.NewRecorder()
	handler.ServeHTTP(addKeyResponse, addKey)
	if addKeyResponse.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated POST /addkey status = %d, want 401", addKeyResponse.Code)
	}

	deleteKey := httptest.NewRequest(http.MethodDelete, "/delete", strings.NewReader(`{"datastore":"app","key":"color"}`))
	deleteKeyResponse := httptest.NewRecorder()
	handler.ServeHTTP(deleteKeyResponse, deleteKey)
	if deleteKeyResponse.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated DELETE /delete status = %d, want 401", deleteKeyResponse.Code)
	}

	getKey := httptest.NewRequest(http.MethodGet, "/get?datastore=app&key=color", nil)
	getKeyResponse := httptest.NewRecorder()
	handler.ServeHTTP(getKeyResponse, getKey)
	if getKeyResponse.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated GET /get status = %d, want 401", getKeyResponse.Code)
	}
}

func TestDatastoreEndpoints(t *testing.T) {
	handler := newTestHandler(t)

	loginRequest := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(`{"loginname":"alice","password":"secret"}`))
	loginResponse := httptest.NewRecorder()
	handler.ServeHTTP(loginResponse, loginRequest)
	if loginResponse.Code != http.StatusOK {
		t.Fatalf("POST /login status = %d, want 200: %s", loginResponse.Code, loginResponse.Body.String())
	}
	var loginBody struct {
		AccessToken string `json:"AccesToken"`
	}
	if err := json.Unmarshal(loginResponse.Body.Bytes(), &loginBody); err != nil {
		t.Fatal(err)
	}
	token := loginBody.AccessToken

	add := func(datastore, key, value string) *httptest.ResponseRecorder {
		var body bytes.Buffer
		if err := json.NewEncoder(&body).Encode(map[string]string{
			"datastore": datastore,
			"key":       key,
			"value":     value,
		}); err != nil {
			t.Fatal(err)
		}
		request := httptest.NewRequest(http.MethodPost, "/addkey", &body)
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Authorization", "Bearer "+token)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		return response
	}

	response := add("app", "color", "blue")
	if response.Code != http.StatusCreated {
		t.Fatalf("POST /addkey status = %d, want 201: %s", response.Code, response.Body.String())
	}
	var countBody struct {
		Count int `json:"count"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &countBody); err != nil {
		t.Fatal(err)
	}
	if countBody.Count != 1 {
		t.Fatalf("first add count = %d, want 1", countBody.Count)
	}

	response = add("app", "color", "red")
	if response.Code != http.StatusCreated {
		t.Fatalf("second POST /addkey status = %d, want 201", response.Code)
	}
	if err := json.Unmarshal(response.Body.Bytes(), &countBody); err != nil {
		t.Fatal(err)
	}
	if countBody.Count != 2 {
		t.Fatalf("second add count = %d, want 2", countBody.Count)
	}

	add("app", "name", "app")

	getRequest := httptest.NewRequest(http.MethodGet, "/get?datastore=app&key=color", nil)
	getRequest.Header.Set("Authorization", "Bearer "+token)
	getResponse := httptest.NewRecorder()
	handler.ServeHTTP(getResponse, getRequest)
	if getResponse.Code != http.StatusOK {
		t.Fatalf("GET /get status = %d, want 200: %s", getResponse.Code, getResponse.Body.String())
	}
	var getBody struct {
		Values []string `json:"values"`
	}
	if err := json.Unmarshal(getResponse.Body.Bytes(), &getBody); err != nil {
		t.Fatal(err)
	}
	if len(getBody.Values) != 2 {
		t.Fatalf("got %d values, want 2: %v", len(getBody.Values), getBody.Values)
	}

	deleteRequest := httptest.NewRequest(http.MethodDelete, "/delete", strings.NewReader(`{"datastore":"app","key":"color"}`))
	deleteRequest.Header.Set("Authorization", "Bearer "+token)
	deleteResponse := httptest.NewRecorder()
	handler.ServeHTTP(deleteResponse, deleteRequest)
	if deleteResponse.Code != http.StatusOK {
		t.Fatalf("DELETE /delete status = %d, want 200: %s", deleteResponse.Code, deleteResponse.Body.String())
	}
	var deletedBody struct {
		Deleted int `json:"deleted"`
	}
	if err := json.Unmarshal(deleteResponse.Body.Bytes(), &deletedBody); err != nil {
		t.Fatal(err)
	}
	if deletedBody.Deleted != 2 {
		t.Fatalf("deleted = %d, want 2", deletedBody.Deleted)
	}

	updateRequest := httptest.NewRequest(http.MethodPatch, "/update", strings.NewReader(`{"datastore":"app","key":"name","value":"updated"}`))
	updateRequest.Header.Set("Authorization", "Bearer "+token)
	updateResponse := httptest.NewRecorder()
	handler.ServeHTTP(updateResponse, updateRequest)
	if updateResponse.Code != http.StatusOK {
		t.Fatalf("PATCH /update status = %d, want 200: %s", updateResponse.Code, updateResponse.Body.String())
	}
	var updatedBody struct {
		Updated int `json:"updated"`
	}
	if err := json.Unmarshal(updateResponse.Body.Bytes(), &updatedBody); err != nil {
		t.Fatal(err)
	}
	if updatedBody.Updated != 1 {
		t.Fatalf("updated = %d, want 1", updatedBody.Updated)
	}

	getRequest = httptest.NewRequest(http.MethodGet, "/get?datastore=app&key=color", nil)
	getRequest.Header.Set("Authorization", "Bearer "+token)
	getResponse = httptest.NewRecorder()
	handler.ServeHTTP(getResponse, getRequest)
	if getResponse.Code != http.StatusOK {
		t.Fatalf("GET /get after delete status = %d, want 200", getResponse.Code)
	}
	if err := json.Unmarshal(getResponse.Body.Bytes(), &getBody); err != nil {
		t.Fatal(err)
	}
	if len(getBody.Values) != 0 {
		t.Fatalf("got %d values after delete, want 0", len(getBody.Values))
	}
}

func TestGetDatastoreEndpoint(t *testing.T) {
	handler := newTestHandler(t)

	loginRequest := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(`{"loginname":"alice","password":"secret"}`))
	loginResponse := httptest.NewRecorder()
	handler.ServeHTTP(loginResponse, loginRequest)
	if loginResponse.Code != http.StatusOK {
		t.Fatalf("POST /login status = %d, want 200", loginResponse.Code)
	}
	var loginBody struct {
		AccessToken string `json:"AccesToken"`
	}
	if err := json.Unmarshal(loginResponse.Body.Bytes(), &loginBody); err != nil {
		t.Fatal(err)
	}
	token := loginBody.AccessToken

	// seed data via /addkey
	body := bytes.NewBufferString(`{"datastore":"app","key":"color","value":"blue"}`)
	req := httptest.NewRequest(http.MethodPost, "/addkey", body)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	resp := httptest.NewRecorder()
	handler.ServeHTTP(resp, req)
	if resp.Code != http.StatusCreated {
		t.Fatalf("POST /addkey status = %d, want 201", resp.Code)
	}

	getRequest := httptest.NewRequest(http.MethodGet, "/getdatastore?datastore=app", nil)
	getRequest.Header.Set("Authorization", "Bearer "+token)
	getResponse := httptest.NewRecorder()
	handler.ServeHTTP(getResponse, getRequest)
	if getResponse.Code != http.StatusOK {
		t.Fatalf("GET /getdatastore status = %d, want 200: %s", getResponse.Code, getResponse.Body.String())
	}
	var getBody struct {
		Datastore string           `json:"datastore"`
		Records   []map[string]any `json:"records"`
	}
	if err := json.Unmarshal(getResponse.Body.Bytes(), &getBody); err != nil {
		t.Fatal(err)
	}
	if getBody.Datastore != "app" {
		t.Fatalf("datastore = %q, want app", getBody.Datastore)
	}
	if len(getBody.Records) != 1 {
		t.Fatalf("expected 1 record, got %d", len(getBody.Records))
	}
	if id, ok := getBody.Records[0]["id"]; !ok || id == "" {
		t.Fatal("record missing non-empty id")
	}
	if _, ok := getBody.Records[0]["added_at"]; !ok {
		t.Fatal("record missing added_at")
	}

	missingRequest := httptest.NewRequest(http.MethodGet, "/getdatastore?datastore=nonexistent", nil)
	missingRequest.Header.Set("Authorization", "Bearer "+token)
	missingResponse := httptest.NewRecorder()
	handler.ServeHTTP(missingResponse, missingRequest)
	if missingResponse.Code != http.StatusOK {
		t.Fatalf("GET /getdatastore missing status = %d, want 200", missingResponse.Code)
	}
	var missingBody struct {
		Records []map[string]any `json:"records"`
	}
	if err := json.Unmarshal(missingResponse.Body.Bytes(), &missingBody); err != nil {
		t.Fatal(err)
	}
	if len(missingBody.Records) != 0 {
		t.Fatalf("expected 0 records for missing datastore, got %d", len(missingBody.Records))
	}
}

func TestSetupDatastoreEndpoint(t *testing.T) {
	handler := newTestHandler(t)

	loginRequest := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(`{"loginname":"alice","password":"secret"}`))
	loginResponse := httptest.NewRecorder()
	handler.ServeHTTP(loginResponse, loginRequest)
	if loginResponse.Code != http.StatusOK {
		t.Fatalf("POST /login status = %d, want 200", loginResponse.Code)
	}
	var loginBody struct {
		AccessToken string `json:"AccesToken"`
	}
	if err := json.Unmarshal(loginResponse.Body.Bytes(), &loginBody); err != nil {
		t.Fatal(err)
	}
	token := loginBody.AccessToken

	setupBody := bytes.NewBufferString(`{"datastore":"app","key_unique":true,"value_unique":false,"key_value_unique":true}`)
	req := httptest.NewRequest(http.MethodPost, "/setupdatastore", setupBody)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	resp := httptest.NewRecorder()
	handler.ServeHTTP(resp, req)
	if resp.Code != http.StatusOK {
		t.Fatalf("POST /setupdatastore status = %d, want 200: %s", resp.Code, resp.Body.String())
	}
	var setupBodyResp struct {
		Datastore string          `json:"datastore"`
		Rules     map[string]bool `json:"rules"`
	}
	if err := json.Unmarshal(resp.Body.Bytes(), &setupBodyResp); err != nil {
		t.Fatal(err)
	}
	if setupBodyResp.Datastore != "app" {
		t.Fatalf("datastore = %q, want app", setupBodyResp.Datastore)
	}
	if !setupBodyResp.Rules["key_unique"] {
		t.Fatal("expected key_unique=true")
	}
	if setupBodyResp.Rules["value_unique"] {
		t.Fatal("expected value_unique=false")
	}
	if !setupBodyResp.Rules["key_value_unique"] {
		t.Fatal("expected key_value_unique=true")
	}
}

func TestGetSetupDatastoreEndpoint(t *testing.T) {
	handler := newTestHandler(t)

	loginRequest := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(`{"loginname":"alice","password":"secret"}`))
	loginResponse := httptest.NewRecorder()
	handler.ServeHTTP(loginResponse, loginRequest)
	if loginResponse.Code != http.StatusOK {
		t.Fatalf("POST /login status = %d, want 200", loginResponse.Code)
	}
	var loginBody struct {
		AccessToken string `json:"AccesToken"`
	}
	if err := json.Unmarshal(loginResponse.Body.Bytes(), &loginBody); err != nil {
		t.Fatal(err)
	}
	token := loginBody.AccessToken

	// Setup rules first via POST
	setupBody := bytes.NewBufferString(`{"datastore":"app","key_unique":true,"value_unique":false,"key_value_unique":true}`)
	req := httptest.NewRequest(http.MethodPost, "/setupdatastore", setupBody)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	resp := httptest.NewRecorder()
	handler.ServeHTTP(resp, req)
	if resp.Code != http.StatusOK {
		t.Fatalf("POST /setupdatastore status = %d, want 200: %s", resp.Code, resp.Body.String())
	}

	// Retrieve rules via GET
	getReq := httptest.NewRequest(http.MethodGet, "/setupdatastore?datastore=app", nil)
	getReq.Header.Set("Authorization", "Bearer "+token)
	getResp := httptest.NewRecorder()
	handler.ServeHTTP(getResp, getReq)
	if getResp.Code != http.StatusOK {
		t.Fatalf("GET /setupdatastore status = %d, want 200: %s", getResp.Code, getResp.Body.String())
	}
	var getBody struct {
		Datastore string          `json:"datastore"`
		Rules     map[string]bool `json:"rules"`
	}
	if err := json.Unmarshal(getResp.Body.Bytes(), &getBody); err != nil {
		t.Fatal(err)
	}
	if getBody.Datastore != "app" {
		t.Fatalf("datastore = %q, want app", getBody.Datastore)
	}
	if !getBody.Rules["key_unique"] {
		t.Fatal("expected key_unique=true")
	}
	if getBody.Rules["value_unique"] {
		t.Fatal("expected value_unique=false")
	}
	if !getBody.Rules["key_value_unique"] {
		t.Fatal("expected key_value_unique=true")
	}

	// Missing datastore param returns 400
	noParamReq := httptest.NewRequest(http.MethodGet, "/setupdatastore", nil)
	noParamReq.Header.Set("Authorization", "Bearer "+token)
	noParamResp := httptest.NewRecorder()
	handler.ServeHTTP(noParamResp, noParamReq)
	if noParamResp.Code != http.StatusBadRequest {
		t.Fatalf("GET /setupdatastore no param status = %d, want 400", noParamResp.Code)
	}

	// Unauth returns 401
	unauthReq := httptest.NewRequest(http.MethodGet, "/setupdatastore?datastore=app", nil)
	unauthResp := httptest.NewRecorder()
	handler.ServeHTTP(unauthResp, unauthReq)
	if unauthResp.Code != http.StatusUnauthorized {
		t.Fatalf("GET /setupdatastore unauth status = %d, want 401", unauthResp.Code)
	}
}

func TestSettingsEndpoints(t *testing.T) {
	handler := newTestHandler(t)

	loginRequest := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(`{"loginname":"alice","password":"secret"}`))
	loginResponse := httptest.NewRecorder()
	handler.ServeHTTP(loginResponse, loginRequest)
	if loginResponse.Code != http.StatusOK {
		t.Fatalf("POST /login status = %d, want 200", loginResponse.Code)
	}
	var loginBody struct {
		AccessToken string `json:"AccesToken"`
	}
	if err := json.Unmarshal(loginResponse.Body.Bytes(), &loginBody); err != nil {
		t.Fatal(err)
	}
	token := loginBody.AccessToken

	// GET /settings returns current settings
	getReq := httptest.NewRequest(http.MethodGet, "/settings", nil)
	getReq.Header.Set("Authorization", "Bearer "+token)
	getResp := httptest.NewRecorder()
	handler.ServeHTTP(getResp, getReq)
	if getResp.Code != http.StatusOK {
		t.Fatalf("GET /settings status = %d, want 200: %s", getResp.Code, getResp.Body.String())
	}
	var settingsBody struct {
		Port        int    `json:"port"`
		LogRequests bool   `json:"log_requests"`
		UpstreamID  string `json:"upstream_id"`
	}
	if err := json.Unmarshal(getResp.Body.Bytes(), &settingsBody); err != nil {
		t.Fatal(err)
	}
	if settingsBody.LogRequests {
		t.Fatalf("log_requests = %v, want false", settingsBody.LogRequests)
	}

	// POST /settings updates log_requests
	postBody := bytes.NewBufferString(`{"log_requests":true}`)
	postReq := httptest.NewRequest(http.MethodPost, "/settings", postBody)
	postReq.Header.Set("Content-Type", "application/json")
	postReq.Header.Set("Authorization", "Bearer "+token)
	postResp := httptest.NewRecorder()
	handler.ServeHTTP(postResp, postReq)
	if postResp.Code != http.StatusOK {
		t.Fatalf("POST /settings status = %d, want 200: %s", postResp.Code, postResp.Body.String())
	}
	var updatedBody struct {
		LogRequests bool `json:"log_requests"`
	}
	if err := json.Unmarshal(postResp.Body.Bytes(), &updatedBody); err != nil {
		t.Fatal(err)
	}
	if !updatedBody.LogRequests {
		t.Fatal("log_requests was not updated to true")
	}

	// GET /settings confirms the update persisted
	getResp2 := httptest.NewRecorder()
	handler.ServeHTTP(getResp2, getReq)
	if getResp2.Code != http.StatusOK {
		t.Fatalf("GET /settings status = %d, want 200: %s", getResp2.Code, getResp2.Body.String())
	}
	var settingsBody2 struct {
		LogRequests bool `json:"log_requests"`
	}
	if err := json.Unmarshal(getResp2.Body.Bytes(), &settingsBody2); err != nil {
		t.Fatal(err)
	}
	if !settingsBody2.LogRequests {
		t.Fatal("log_requests did not persist after POST /settings")
	}

	// Unauth returns 401
	unauthReq := httptest.NewRequest(http.MethodGet, "/settings", nil)
	unauthResp := httptest.NewRecorder()
	handler.ServeHTTP(unauthResp, unauthReq)
	if unauthResp.Code != http.StatusUnauthorized {
		t.Fatalf("GET /settings unauth status = %d, want 401", unauthResp.Code)
	}

	// Invalid port returns 400
	invalidPortBody := bytes.NewBufferString(`{"port":99999}`)
	invalidPortReq := httptest.NewRequest(http.MethodPost, "/settings", invalidPortBody)
	invalidPortReq.Header.Set("Content-Type", "application/json")
	invalidPortReq.Header.Set("Authorization", "Bearer "+token)
	invalidPortResp := httptest.NewRecorder()
	handler.ServeHTTP(invalidPortResp, invalidPortReq)
	if invalidPortResp.Code != http.StatusBadRequest {
		t.Fatalf("POST /settings invalid port status = %d, want 400", invalidPortResp.Code)
	}
}

func TestRefreshEndpoint(t *testing.T) {
	handler := newTestHandler(t)

	// GET /refresh requires authentication.
	refreshReq := httptest.NewRequest(http.MethodGet, "/refresh", nil)
	refreshResp := httptest.NewRecorder()
	handler.ServeHTTP(refreshResp, refreshReq)
	if refreshResp.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated GET /refresh status = %d, want 401", refreshResp.Code)
	}

	loginReq := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(`{"loginname":"alice","password":"secret"}`))
	loginReq.Header.Set("Content-Type", "application/json")
	loginResp := httptest.NewRecorder()
	handler.ServeHTTP(loginResp, loginReq)
	if loginResp.Code != http.StatusOK {
		t.Fatalf("POST /login status = %d, want 200: %s", loginResp.Code, loginResp.Body.String())
	}
	var loginBody struct {
		AccessToken string `json:"AccesToken"`
	}
	if err := json.Unmarshal(loginResp.Body.Bytes(), &loginBody); err != nil {
		t.Fatal(err)
	}
	refreshReq = httptest.NewRequest(http.MethodGet, "/refresh", nil)
	refreshReq.Header.Set("Authorization", "Bearer "+loginBody.AccessToken)
	refreshResp = httptest.NewRecorder()
	handler.ServeHTTP(refreshResp, refreshReq)
	if refreshResp.Code != http.StatusOK {
		t.Fatalf("authenticated GET /refresh status = %d, want 200: %s", refreshResp.Code, refreshResp.Body.String())
	}
	var refreshBody struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(refreshResp.Body.Bytes(), &refreshBody); err != nil {
		t.Fatal(err)
	}
	if refreshBody.Status != "refreshed" {
		t.Fatalf("GET /refresh status = %q, want refreshed", refreshBody.Status)
	}

	// Wrong method returns 405
	postReq := httptest.NewRequest(http.MethodPost, "/refresh", nil)
	postResp := httptest.NewRecorder()
	handler.ServeHTTP(postResp, postReq)
	if postResp.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST /refresh status = %d, want 405", postResp.Code)
	}
}

func TestUpdateAccessEndpoint(t *testing.T) {
	handler := newTestHandler(t)

	// POST /datastore/access with valid admin token
	body := fmt.Sprintf(`{"token":"local-admin-token","datastore":"todo","read":["alice","bob"],"write":["alice"]}`)
	req := httptest.NewRequest(http.MethodPost, "/datastore/access", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp := httptest.NewRecorder()
	handler.ServeHTTP(resp, req)
	if resp.Code != http.StatusOK {
		t.Fatalf("POST /datastore/access status = %d, want 200: %s", resp.Code, resp.Body.String())
	}
	var accessBody struct {
		Datastore string   `json:"datastore"`
		Read      []string `json:"read"`
		Write     []string `json:"write"`
	}
	if err := json.Unmarshal(resp.Body.Bytes(), &accessBody); err != nil {
		t.Fatal(err)
	}
	if accessBody.Datastore != "todo" {
		t.Fatalf("datastore = %q, want todo", accessBody.Datastore)
	}
	if len(accessBody.Read) != 2 || accessBody.Read[0] != "alice" || accessBody.Read[1] != "bob" {
		t.Fatalf("read = %v, want [alice bob]", accessBody.Read)
	}
	if len(accessBody.Write) != 1 || accessBody.Write[0] != "alice" {
		t.Fatalf("write = %v, want [alice]", accessBody.Write)
	}

	// Wrong token returns 401
	badBody := fmt.Sprintf(`{"token":"wrong-token","datastore":"todo","read":["alice"],"write":["alice"]}`)
	badReq := httptest.NewRequest(http.MethodPost, "/datastore/access", strings.NewReader(badBody))
	badReq.Header.Set("Content-Type", "application/json")
	badResp := httptest.NewRecorder()
	handler.ServeHTTP(badResp, badReq)
	if badResp.Code != http.StatusUnauthorized {
		t.Fatalf("POST /datastore/access bad token status = %d, want 401", badResp.Code)
	}

	// Missing token returns 400
	missingBody := fmt.Sprintf(`{"datastore":"todo","read":["alice"],"write":["alice"]}`)
	missingReq := httptest.NewRequest(http.MethodPost, "/datastore/access", strings.NewReader(missingBody))
	missingReq.Header.Set("Content-Type", "application/json")
	missingResp := httptest.NewRecorder()
	handler.ServeHTTP(missingResp, missingReq)
	if missingResp.Code != http.StatusBadRequest {
		t.Fatalf("POST /datastore/access missing token status = %d, want 400", missingResp.Code)
	}

	// Missing datastore returns 400
	missingDsBody := fmt.Sprintf(`{"token":"local-admin-token","read":["alice"],"write":["alice"]}`)
	missingDsReq := httptest.NewRequest(http.MethodPost, "/datastore/access", strings.NewReader(missingDsBody))
	missingDsReq.Header.Set("Content-Type", "application/json")
	missingDsResp := httptest.NewRecorder()
	handler.ServeHTTP(missingDsResp, missingDsReq)
	if missingDsResp.Code != http.StatusBadRequest {
		t.Fatalf("POST /datastore/access missing datastore status = %d, want 400", missingDsResp.Code)
	}

	// Wrong method returns 401 (authentication required)
	getReq := httptest.NewRequest(http.MethodGet, "/datastore/access", nil)
	getResp := httptest.NewRecorder()
	handler.ServeHTTP(getResp, getReq)
	if getResp.Code != http.StatusUnauthorized {
		t.Fatalf("GET /datastore/access status = %d, want 401", getResp.Code)
	}
}

func TestRequestLogging(t *testing.T) {
	tempDir := t.TempDir()
	passwordHash, err := bcrypt.GenerateFromPassword([]byte("secret"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	loginFile := filepath.Join(tempDir, "logins.json")
	loginData, err := json.Marshal(map[string]map[string]string{
		"users": {"alice": string(passwordHash)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(loginFile, loginData, 0600); err != nil {
		t.Fatal(err)
	}
	authenticator, err := auth.NewService(loginFile, filepath.Join(tempDir, "access_tokens"))
	if err != nil {
		t.Fatal(err)
	}
	datastoreService, err := datastore.NewService(filepath.Join(tempDir, "datastores"))
	if err != nil {
		t.Fatal(err)
	}
	settingsFile := filepath.Join(tempDir, "settings.json")
	if err := os.WriteFile(settingsFile, []byte(`{"log_requests":false}`), 0600); err != nil {
		t.Fatal(err)
	}
	handler := NewHandler(authenticator, "local-admin-token", datastoreService, settingsFile, "", "", "test-version")

	var logBuf bytes.Buffer
	oldWriter := log.Writer()
	log.SetOutput(&logBuf)
	t.Cleanup(func() { log.SetOutput(oldWriter) })

	// log_requests disabled: no request log lines
	req := httptest.NewRequest(http.MethodGet, "/time", nil)
	resp := httptest.NewRecorder()
	handler.ServeHTTP(resp, req)
	if resp.Code != http.StatusOK {
		t.Fatalf("GET /time status = %d, want 200", resp.Code)
	}
	if strings.Contains(logBuf.String(), "request:") {
		t.Fatalf("unexpected request log with log_requests disabled: %s", logBuf.String())
	}

	// Enable log_requests
	login := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(`{"loginname":"alice","password":"secret"}`))
	loginResp := httptest.NewRecorder()
	handler.ServeHTTP(loginResp, login)
	if loginResp.Code != http.StatusOK {
		t.Fatalf("POST /login status = %d, want 200", loginResp.Code)
	}
	var loginBody struct {
		AccessToken string `json:"AccesToken"`
	}
	if err := json.Unmarshal(loginResp.Body.Bytes(), &loginBody); err != nil {
		t.Fatal(err)
	}
	token := loginBody.AccessToken

	postBody := bytes.NewBufferString(`{"log_requests":true}`)
	postReq := httptest.NewRequest(http.MethodPost, "/settings", postBody)
	postReq.Header.Set("Content-Type", "application/json")
	postReq.Header.Set("Authorization", "Bearer "+token)
	postResp := httptest.NewRecorder()
	handler.ServeHTTP(postResp, postReq)
	if postResp.Code != http.StatusOK {
		t.Fatalf("POST /settings status = %d, want 200", postResp.Code)
	}

	// log_requests enabled: request log line appears
	logBuf.Reset()
	req = httptest.NewRequest(http.MethodGet, "/time", nil)
	resp = httptest.NewRecorder()
	handler.ServeHTTP(resp, req)
	if resp.Code != http.StatusOK {
		t.Fatalf("GET /time status = %d, want 200", resp.Code)
	}
	if !strings.Contains(logBuf.String(), "request: method=GET path=/time") {
		t.Fatalf("expected request log line, got: %s", logBuf.String())
	}

	// Disable log_requests again
	postBody = bytes.NewBufferString(`{"log_requests":false}`)
	postReq = httptest.NewRequest(http.MethodPost, "/settings", postBody)
	postReq.Header.Set("Content-Type", "application/json")
	postReq.Header.Set("Authorization", "Bearer "+token)
	postResp = httptest.NewRecorder()
	handler.ServeHTTP(postResp, postReq)
	if postResp.Code != http.StatusOK {
		t.Fatalf("POST /settings status = %d, want 200", postResp.Code)
	}

	// log_requests disabled: no new request log lines
	logBuf.Reset()
	req = httptest.NewRequest(http.MethodGet, "/time", nil)
	resp = httptest.NewRecorder()
	handler.ServeHTTP(resp, req)
	if resp.Code != http.StatusOK {
		t.Fatalf("GET /time status = %d, want 200", resp.Code)
	}
	if strings.Contains(logBuf.String(), "request:") {
		t.Fatalf("unexpected request log with log_requests disabled: %s", logBuf.String())
	}
}

func TestSettingsBackupOnChange(t *testing.T) {
	handler := newTestHandler(t)

	loginRequest := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(`{"loginname":"alice","password":"secret"}`))
	loginResponse := httptest.NewRecorder()
	handler.ServeHTTP(loginResponse, loginRequest)
	if loginResponse.Code != http.StatusOK {
		t.Fatalf("POST /login status = %d, want 200", loginResponse.Code)
	}
	var loginBody struct {
		AccessToken string `json:"AccesToken"`
	}
	if err := json.Unmarshal(loginResponse.Body.Bytes(), &loginBody); err != nil {
		t.Fatal(err)
	}
	token := loginBody.AccessToken

	// No change: posting the same value should not create a backup
	sameBody := bytes.NewBufferString(`{"log_requests":false}`)
	sameReq := httptest.NewRequest(http.MethodPost, "/settings", sameBody)
	sameReq.Header.Set("Content-Type", "application/json")
	sameReq.Header.Set("Authorization", "Bearer "+token)
	sameResp := httptest.NewRecorder()
	handler.ServeHTTP(sameResp, sameReq)
	if sameResp.Code != http.StatusOK {
		t.Fatalf("POST /settings same value status = %d, want 200: %s", sameResp.Code, sameResp.Body.String())
	}

	entries, err := os.ReadDir(filepath.Dir(newTestHandlerSettingsFile))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "settings.json.") {
			t.Fatalf("unexpected backup file created for no-op update: %s", e.Name())
		}
	}

	// Change: posting a different value should create a backup
	changeBody := bytes.NewBufferString(`{"log_requests":true}`)
	changeReq := httptest.NewRequest(http.MethodPost, "/settings", changeBody)
	changeReq.Header.Set("Content-Type", "application/json")
	changeReq.Header.Set("Authorization", "Bearer "+token)
	changeResp := httptest.NewRecorder()
	handler.ServeHTTP(changeResp, changeReq)
	if changeResp.Code != http.StatusOK {
		t.Fatalf("POST /settings change status = %d, want 200: %s", changeResp.Code, changeResp.Body.String())
	}

	entries, err = os.ReadDir(filepath.Dir(newTestHandlerSettingsFile))
	if err != nil {
		t.Fatal(err)
	}
	foundBackup := false
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "settings.json.") {
			foundBackup = true
		}
	}
	if !foundBackup {
		t.Fatal("expected a backup file to be created after a settings change")
	}
}

var newTestHandlerSettingsFile string

func TestDbEndpointRequiresAdminToken(t *testing.T) {
	handler := newTestHandler(t)

	// No body returns 400
	noBody := httptest.NewRequest(http.MethodGet, "/db", nil)
	noBodyResp := httptest.NewRecorder()
	handler.ServeHTTP(noBodyResp, noBody)
	if noBodyResp.Code != http.StatusBadRequest {
		t.Fatalf("GET /db no body status = %d, want 400", noBodyResp.Code)
	}

	// Wrong token returns 401
	wrongBody := httptest.NewRequest(http.MethodGet, "/db", strings.NewReader(`{"token":"wrong-token"}`))
	wrongBody.Header.Set("Content-Type", "application/json")
	wrongResp := httptest.NewRecorder()
	handler.ServeHTTP(wrongResp, wrongBody)
	if wrongResp.Code != http.StatusUnauthorized {
		t.Fatalf("GET /db wrong token status = %d, want 401", wrongResp.Code)
	}

	// Empty token returns 401
	emptyBody := httptest.NewRequest(http.MethodGet, "/db", strings.NewReader(`{}`))
	emptyBody.Header.Set("Content-Type", "application/json")
	emptyResp := httptest.NewRecorder()
	handler.ServeHTTP(emptyResp, emptyBody)
	if emptyResp.Code != http.StatusUnauthorized {
		t.Fatalf("GET /db empty token status = %d, want 401", emptyResp.Code)
	}

	// Valid admin token returns 200
	validBody := httptest.NewRequest(http.MethodGet, "/db", strings.NewReader(`{"token":"local-admin-token"}`))
	validBody.Header.Set("Content-Type", "application/json")
	validResp := httptest.NewRecorder()
	handler.ServeHTTP(validResp, validBody)
	if validResp.Code != http.StatusOK {
		t.Fatalf("GET /db valid token status = %d, want 200: %s", validResp.Code, validResp.Body.String())
	}
	if validResp.Header().Get("Content-Type") != "text/plain; charset=utf-8" {
		t.Errorf("Content-Type = %q, want text/plain; charset=utf-8", validResp.Header().Get("Content-Type"))
	}

	// Valid Bearer token in Authorization header returns 200
	bearerReq := httptest.NewRequest(http.MethodGet, "/db", nil)
	bearerReq.Header.Set("Authorization", "Bearer local-admin-token")
	bearerResp := httptest.NewRecorder()
	handler.ServeHTTP(bearerResp, bearerReq)
	if bearerResp.Code != http.StatusOK {
		t.Fatalf("GET /db bearer token status = %d, want 200: %s", bearerResp.Code, bearerResp.Body.String())
	}

	// Valid AccesToken header returns 200
	accesTokenReq := httptest.NewRequest(http.MethodGet, "/db", nil)
	accesTokenReq.Header.Set("AccesToken", "local-admin-token")
	accesTokenResp := httptest.NewRecorder()
	handler.ServeHTTP(accesTokenResp, accesTokenReq)
	if accesTokenResp.Code != http.StatusOK {
		t.Fatalf("GET /db AccesToken header status = %d, want 200: %s", accesTokenResp.Code, accesTokenResp.Body.String())
	}

	// Wrong Bearer token returns 401
	wrongBearerReq := httptest.NewRequest(http.MethodGet, "/db", nil)
	wrongBearerReq.Header.Set("Authorization", "Bearer wrong-token")
	wrongBearerResp := httptest.NewRecorder()
	handler.ServeHTTP(wrongBearerResp, wrongBearerReq)
	if wrongBearerResp.Code != http.StatusUnauthorized {
		t.Fatalf("GET /db wrong bearer token status = %d, want 401", wrongBearerResp.Code)
	}

	// Wrong method returns 405
	postReq := httptest.NewRequest(http.MethodPost, "/db", strings.NewReader(`{"token":"local-admin-token"}`))
	postResp := httptest.NewRecorder()
	handler.ServeHTTP(postResp, postReq)
	if postResp.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST /db status = %d, want 405", postResp.Code)
	}
}

func TestRobotsTxtEndpoint(t *testing.T) {
	handler := newTestHandler(t)

	// Public endpoint, no auth required
	req := httptest.NewRequest(http.MethodGet, "/robots.txt", nil)
	resp := httptest.NewRecorder()
	handler.ServeHTTP(resp, req)
	if resp.Code != http.StatusOK {
		t.Fatalf("GET /robots.txt status = %d, want 200", resp.Code)
	}
	if resp.Header().Get("Content-Type") != "text/plain; charset=utf-8" {
		t.Errorf("Content-Type = %q, want text/plain; charset=utf-8", resp.Header().Get("Content-Type"))
	}
	body := resp.Body.String()
	if !strings.Contains(body, "Disallow: /db") {
		t.Error("/robots.txt does not disallow /db")
	}
	if !strings.Contains(body, "Allow: /time") {
		t.Error("/robots.txt does not allow /time")
	}
	if !strings.Contains(body, "Allow: /docs") {
		t.Error("/robots.txt does not allow /docs")
	}
	if !strings.Contains(body, "Allow: /openapi.json") {
		t.Error("/robots.txt does not allow /openapi.json")
	}
	if !strings.Contains(body, "User-agent: *") {
		t.Error("/robots.txt missing User-agent: *")
	}

	// Wrong method returns 405
	postReq := httptest.NewRequest(http.MethodPost, "/robots.txt", nil)
	postResp := httptest.NewRecorder()
	handler.ServeHTTP(postResp, postReq)
	if postResp.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST /robots.txt status = %d, want 405", postResp.Code)
	}
}

func TestDatastoreWSRequiresAuthentication(t *testing.T) {
	handler := newTestHandler(t)
	server := httptest.NewServer(handler)
	defer server.Close()

	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/getdatastorews"
	dialer := websocket.Dialer{}
	conn, _, err := dialer.Dial(wsURL, nil)
	if err == nil {
		conn.Close()
		t.Fatal("expected websocket dial without auth to fail")
	}
}

func TestDatastoreWSReceivesEvents(t *testing.T) {
	handler := newTestHandler(t)

	// Login to get a token
	loginRequest := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(`{"loginname":"alice","password":"secret"}`))
	loginResponse := httptest.NewRecorder()
	handler.ServeHTTP(loginResponse, loginRequest)
	if loginResponse.Code != http.StatusOK {
		t.Fatalf("POST /login status = %d, want 200", loginResponse.Code)
	}
	var loginBody struct {
		AccessToken string `json:"AccesToken"`
	}
	if err := json.Unmarshal(loginResponse.Body.Bytes(), &loginBody); err != nil {
		t.Fatal(err)
	}
	token := loginBody.AccessToken

	server := httptest.NewServer(handler)
	defer server.Close()

	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/getdatastorews?token=" + token
	dialer := websocket.Dialer{}
	conn, _, err := dialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("websocket dial: %v", err)
	}
	defer conn.Close()

	// Add a key via HTTP
	addReq := httptest.NewRequest(http.MethodPost, "/addkey", strings.NewReader(`{"datastore":"app","key":"color","value":"blue"}`))
	addReq.Header.Set("Content-Type", "application/json")
	addReq.Header.Set("Authorization", "Bearer "+token)
	addResp := httptest.NewRecorder()
	handler.ServeHTTP(addResp, addReq)
	if addResp.Code != http.StatusCreated {
		t.Fatalf("POST /addkey status = %d, want 201: %s", addResp.Code, addResp.Body.String())
	}

	// Read the websocket event
	conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	var event datastore.Event
	if err := conn.ReadJSON(&event); err != nil {
		t.Fatalf("websocket read: %v", err)
	}
	if event.Action != "add" {
		t.Fatalf("event action = %q, want add", event.Action)
	}
	if event.Datastore != "app" {
		t.Fatalf("event datastore = %q, want app", event.Datastore)
	}
	if event.Key != "color" {
		t.Fatalf("event key = %q, want color", event.Key)
	}

	// Delete the key via HTTP
	deleteReq := httptest.NewRequest(http.MethodDelete, "/delete", strings.NewReader(`{"datastore":"app","key":"color"}`))
	deleteReq.Header.Set("Content-Type", "application/json")
	deleteReq.Header.Set("Authorization", "Bearer "+token)
	deleteResp := httptest.NewRecorder()
	handler.ServeHTTP(deleteResp, deleteReq)
	if deleteResp.Code != http.StatusOK {
		t.Fatalf("DELETE /delete status = %d, want 200: %s", deleteResp.Code, deleteResp.Body.String())
	}

	// Read the delete event
	conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	if err := conn.ReadJSON(&event); err != nil {
		t.Fatalf("websocket read delete: %v", err)
	}
	if event.Action != "delete" {
		t.Fatalf("event action = %q, want delete", event.Action)
	}
	if event.Key != "color" {
		t.Fatalf("event key = %q, want color", event.Key)
	}
}

func TestKeysInDatastoreEndpoint(t *testing.T) {
	handler := newTestHandler(t)

	loginRequest := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(`{"loginname":"alice","password":"secret"}`))
	loginResponse := httptest.NewRecorder()
	handler.ServeHTTP(loginResponse, loginRequest)
	if loginResponse.Code != http.StatusOK {
		t.Fatalf("POST /login status = %d, want 200", loginResponse.Code)
	}
	var loginBody struct {
		AccessToken string `json:"AccesToken"`
	}
	if err := json.Unmarshal(loginResponse.Body.Bytes(), &loginBody); err != nil {
		t.Fatal(err)
	}
	token := loginBody.AccessToken

	// Seed data via /addkey
	add := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/addkey", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		resp := httptest.NewRecorder()
		handler.ServeHTTP(resp, req)
		return resp
	}

	if resp := add(`{"datastore":"app","key":"color","value":"blue"}`); resp.Code != http.StatusCreated {
		t.Fatalf("first add status = %d, want 201", resp.Code)
	}
	if resp := add(`{"datastore":"app","key":"color","value":"red"}`); resp.Code != http.StatusCreated {
		t.Fatalf("second add status = %d, want 201", resp.Code)
	}
	if resp := add(`{"datastore":"app","key":"name","value":"app"}`); resp.Code != http.StatusCreated {
		t.Fatalf("third add status = %d, want 201", resp.Code)
	}
	if resp := add(`{"datastore":"other","key":"color","value":"green"}`); resp.Code != http.StatusCreated {
		t.Fatalf("other add status = %d, want 201", resp.Code)
	}

	// Get keys for app datastore
	getReq := httptest.NewRequest(http.MethodGet, "/keysindatastore?datastore=app", nil)
	getReq.Header.Set("Authorization", "Bearer "+token)
	getResp := httptest.NewRecorder()
	handler.ServeHTTP(getResp, getReq)
	if getResp.Code != http.StatusOK {
		t.Fatalf("GET /keysindatastore status = %d, want 200: %s", getResp.Code, getResp.Body.String())
	}
	var keysBody struct {
		Datastore string   `json:"datastore"`
		Keys      []string `json:"keys"`
	}
	if err := json.Unmarshal(getResp.Body.Bytes(), &keysBody); err != nil {
		t.Fatal(err)
	}
	if keysBody.Datastore != "app" {
		t.Fatalf("datastore = %q, want app", keysBody.Datastore)
	}
	if len(keysBody.Keys) != 2 {
		t.Fatalf("expected 2 unique keys, got %d: %v", len(keysBody.Keys), keysBody.Keys)
	}
	seen := map[string]bool{}
	for _, k := range keysBody.Keys {
		if seen[k] {
			t.Fatalf("duplicate key %q in result", k)
		}
		seen[k] = true
	}
	if !seen["color"] || !seen["name"] {
		t.Fatalf("unexpected keys: %v", keysBody.Keys)
	}

	// Missing datastore returns empty keys
	missingReq := httptest.NewRequest(http.MethodGet, "/keysindatastore?datastore=nonexistent", nil)
	missingReq.Header.Set("Authorization", "Bearer "+token)
	missingResp := httptest.NewRecorder()
	handler.ServeHTTP(missingResp, missingReq)
	if missingResp.Code != http.StatusOK {
		t.Fatalf("GET /keysindatastore missing status = %d, want 200", missingResp.Code)
	}
	var missingBody struct {
		Keys []string `json:"keys"`
	}
	if err := json.Unmarshal(missingResp.Body.Bytes(), &missingBody); err != nil {
		t.Fatal(err)
	}
	if len(missingBody.Keys) != 0 {
		t.Fatalf("expected empty keys, got %v", missingBody.Keys)
	}

	// Missing datastore param returns 400
	noParamReq := httptest.NewRequest(http.MethodGet, "/keysindatastore", nil)
	noParamReq.Header.Set("Authorization", "Bearer "+token)
	noParamResp := httptest.NewRecorder()
	handler.ServeHTTP(noParamResp, noParamReq)
	if noParamResp.Code != http.StatusBadRequest {
		t.Fatalf("GET /keysindatastore no param status = %d, want 400", noParamResp.Code)
	}

	// Unauth returns 401
	unauthReq := httptest.NewRequest(http.MethodGet, "/keysindatastore?datastore=app", nil)
	unauthResp := httptest.NewRecorder()
	handler.ServeHTTP(unauthResp, unauthReq)
	if unauthResp.Code != http.StatusUnauthorized {
		t.Fatalf("GET /keysindatastore unauth status = %d, want 401", unauthResp.Code)
	}
}

func TestAuthorizeAndKeysInDatastore(t *testing.T) {
	handler, _ := newTestHandlerWithSQL(t)

	login := func(username string) string {
		loginRequest := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(fmt.Sprintf(`{"loginname":"%s","password":"secret"}`, username)))
		loginResponse := httptest.NewRecorder()
		handler.ServeHTTP(loginResponse, loginRequest)
		if loginResponse.Code != http.StatusOK {
			t.Fatalf("POST /login for %s status = %d, want 200", username, loginResponse.Code)
		}
		var loginBody struct {
			AccessToken string `json:"AccesToken"`
		}
		if err := json.Unmarshal(loginResponse.Body.Bytes(), &loginBody); err != nil {
			t.Fatal(err)
		}
		return loginBody.AccessToken
	}

	createUser := func(username string) {
		newUserRequest := httptest.NewRequest(http.MethodPost, "/newuser", strings.NewReader(fmt.Sprintf(`{"token":"local-admin-token","username":"%s","password":"secret"}`, username)))
		newUserResponse := httptest.NewRecorder()
		handler.ServeHTTP(newUserResponse, newUserRequest)
		if newUserResponse.Code != http.StatusCreated {
			t.Fatalf("POST /newuser for %s status = %d, want 201", username, newUserResponse.Code)
		}
	}

	// Grant write access to app datastore for both users using admin token
	// user1 gets read+write, user2 gets write only (key-level read via /authorize)
	grantAccess := func(datastore string, read, write []string) {
		body := fmt.Sprintf(`{"token":"local-admin-token","datastore":"%s","read":%s,"write":%s}`, datastore, toJSON(read), toJSON(write))
		req := httptest.NewRequest(http.MethodPost, "/datastore/access", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		resp := httptest.NewRecorder()
		handler.ServeHTTP(resp, req)
		if resp.Code != http.StatusOK {
			t.Fatalf("POST /datastore/access status = %d, want 200: %s", resp.Code, resp.Body.String())
		}
	}

	createUser("user1")
	createUser("user2")
	grantAccess("app", []string{"user1"}, []string{"user1", "user2"})

	user1Token := login("user1")
	user2Token := login("user2")

	addKey := func(token, datastore, key, value string) *httptest.ResponseRecorder {
		body := fmt.Sprintf(`{"datastore":"%s","key":"%s","value":"%s"}`, datastore, key, value)
		req := httptest.NewRequest(http.MethodPost, "/addkey", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		resp := httptest.NewRecorder()
		handler.ServeHTTP(resp, req)
		return resp
	}

	authorize := func(token, datastore, key, user string, read, write bool) *httptest.ResponseRecorder {
		body := fmt.Sprintf(`{"datastore":"%s","key":"%s","user":"%s","read":%v,"write":%v}`, datastore, key, user, read, write)
		req := httptest.NewRequest(http.MethodPost, "/authorize", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		resp := httptest.NewRecorder()
		handler.ServeHTTP(resp, req)
		return resp
	}

	getKeys := func(token, datastore string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/keysindatastore?datastore=%s", datastore), nil)
		req.Header.Set("Authorization", "Bearer "+token)
		resp := httptest.NewRecorder()
		handler.ServeHTTP(resp, req)
		return resp
	}

	// user1 creates list1 with item1, item2
	if resp := addKey(user1Token, "app", "list1", "item1"); resp.Code != http.StatusCreated {
		t.Fatalf("addKey list1/item1 status = %d, want 201", resp.Code)
	}
	if resp := addKey(user1Token, "app", "list1", "item2"); resp.Code != http.StatusCreated {
		t.Fatalf("addKey list1/item2 status = %d, want 201", resp.Code)
	}

	// user1 creates list2 with item2-3, item2-4
	if resp := addKey(user1Token, "app", "list2", "item2-3"); resp.Code != http.StatusCreated {
		t.Fatalf("addKey list2/item2-3 status = %d, want 201", resp.Code)
	}
	if resp := addKey(user1Token, "app", "list2", "item2-4"); resp.Code != http.StatusCreated {
		t.Fatalf("addKey list2/item2-4 status = %d, want 201", resp.Code)
	}

	// user1 authorizes list2 to user2 (read access)
	if resp := authorize(user1Token, "app", "list2", "user2", true, false); resp.Code != http.StatusOK {
		t.Fatalf("authorize list2 to user2 status = %d, want 200: %s", resp.Code, resp.Body.String())
	}

	// user2 creates list3 with item3-1
	if resp := addKey(user2Token, "app", "list3", "item3-1"); resp.Code != http.StatusCreated {
		t.Fatalf("addKey list3/item3-1 status = %d, want 201", resp.Code)
	}

	// user2 calls /keysindatastore --> list3 and list2 should show up
	resp := getKeys(user2Token, "app")
	if resp.Code != http.StatusOK {
		t.Fatalf("GET /keysindatastore status = %d, want 200: %s", resp.Code, resp.Body.String())
	}
	var keysBody struct {
		Datastore string   `json:"datastore"`
		Keys      []string `json:"keys"`
	}
	if err := json.Unmarshal(resp.Body.Bytes(), &keysBody); err != nil {
		t.Fatal(err)
	}
	if keysBody.Datastore != "app" {
		t.Fatalf("datastore = %q, want app", keysBody.Datastore)
	}

	// user2 should see their own list3 and user1's shared list2 as "user1/list2"
	expectedKeys := map[string]bool{"list3": true, "user1/list2": true}
	if len(keysBody.Keys) != 2 {
		t.Fatalf("expected 2 keys, got %d: %v", len(keysBody.Keys), keysBody.Keys)
	}
	for _, k := range keysBody.Keys {
		if !expectedKeys[k] {
			t.Fatalf("unexpected key %q, expected: list3, user1/list2", k)
		}
	}
}

func toJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestAddKeyRejectsUniquenessViaHTTP(t *testing.T) {
	handler := newTestHandler(t)

	loginRequest := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(`{"loginname":"alice","password":"secret"}`))
	loginResponse := httptest.NewRecorder()
	handler.ServeHTTP(loginResponse, loginRequest)
	if loginResponse.Code != http.StatusOK {
		t.Fatalf("POST /login status = %d, want 200", loginResponse.Code)
	}
	var loginBody struct {
		AccessToken string `json:"AccesToken"`
	}
	if err := json.Unmarshal(loginResponse.Body.Bytes(), &loginBody); err != nil {
		t.Fatal(err)
	}
	token := loginBody.AccessToken

	add := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/addkey", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		resp := httptest.NewRecorder()
		handler.ServeHTTP(resp, req)
		return resp
	}

	setup := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/setupdatastore", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		resp := httptest.NewRecorder()
		handler.ServeHTTP(resp, req)
		return resp
	}

	// key_unique: reject duplicate key
	if resp := setup(`{"datastore":"app","key_unique":true}`); resp.Code != http.StatusOK {
		t.Fatalf("setup key_unique status = %d, want 200", resp.Code)
	}
	if resp := add(`{"datastore":"app","key":"color","value":"blue"}`); resp.Code != http.StatusCreated {
		t.Fatalf("first add status = %d, want 201", resp.Code)
	}
	if resp := add(`{"datastore":"app","key":"color","value":"red"}`); resp.Code != http.StatusConflict {
		t.Fatalf("duplicate key add status = %d, want 409: %s", resp.Code, resp.Body.String())
	}

	// value_unique: reject duplicate value
	if resp := setup(`{"datastore":"app2","value_unique":true}`); resp.Code != http.StatusOK {
		t.Fatalf("setup value_unique status = %d, want 200", resp.Code)
	}
	if resp := addKeyDatastore("app2", "color", "blue", handler, token); resp.Code != http.StatusCreated {
		t.Fatalf("first add app2 status = %d, want 201", resp.Code)
	}
	if resp := addKeyDatastore("app2", "name", "blue", handler, token); resp.Code != http.StatusConflict {
		t.Fatalf("duplicate value add status = %d, want 409: %s", resp.Code, resp.Body.String())
	}

	// key_value_unique: reject duplicate combination
	if resp := setup(`{"datastore":"app3","key_value_unique":true}`); resp.Code != http.StatusOK {
		t.Fatalf("setup key_value_unique status = %d, want 200", resp.Code)
	}
	if resp := addKeyDatastore("app3", "color", "blue", handler, token); resp.Code != http.StatusCreated {
		t.Fatalf("first add app3 status = %d, want 201", resp.Code)
	}
	if resp := addKeyDatastore("app3", "color", "blue", handler, token); resp.Code != http.StatusConflict {
		t.Fatalf("duplicate combination add status = %d, want 409: %s", resp.Code, resp.Body.String())
	}
	// same key, different value should be allowed
	if resp := addKeyDatastore("app3", "color", "red", handler, token); resp.Code != http.StatusCreated {
		t.Fatalf("same key diff value add status = %d, want 201: %s", resp.Code, resp.Body.String())
	}
}

func addKeyDatastore(datastore, key, value string, handler http.Handler, token string) *httptest.ResponseRecorder {
	body := fmt.Sprintf(`{"datastore":%q,"key":%q,"value":%q}`, datastore, key, value)
	req := httptest.NewRequest(http.MethodPost, "/addkey", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp := httptest.NewRecorder()
	handler.ServeHTTP(resp, req)
	return resp
}

func TestLoginRejectsMalformedRequests(t *testing.T) {
	handler := newTestHandler(t)
	tests := []struct {
		name string
		body string
	}{
		{"invalid JSON", `{`},
		{"missing password", `{"loginname":"alice"}`},
		{"blank login name", `{"loginname":" ","password":"secret"}`},
		{"unknown field", `{"loginname":"alice","password":"secret","admin":true}`},
		{"multiple objects", `{"loginname":"alice","password":"secret"} {}`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(test.body))
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400", response.Code)
			}
		})
	}
}

func TestLoginUnavailableUntilAccountsAreConfigured(t *testing.T) {
	tempDir := t.TempDir()
	authenticator, err := auth.NewService(
		filepath.Join(tempDir, "data", "logins.json"),
		filepath.Join(tempDir, "data", "access_tokens"),
	)
	if err != nil {
		t.Fatal(err)
	}
	datastoreService, err := datastore.NewService(filepath.Join(tempDir, "datastores"))
	if err != nil {
		t.Fatal(err)
	}
	settingsFile := filepath.Join(tempDir, "settings.json")
	if err := os.WriteFile(settingsFile, []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}

	handler := NewHandler(authenticator, "local-admin-token", datastoreService, settingsFile, "", "", "test-version")
	request := httptest.NewRequest(http.MethodPost, "/login", bytes.NewBufferString(`{"loginname":"alice","password":"secret"}`))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("POST /login status = %d, want 503", response.Code)
	}
}

func TestAuthenticationStorageErrorsReturnServerError(t *testing.T) {
	tempDir := t.TempDir()
	settingsFile := filepath.Join(tempDir, "settings.json")
	if err := os.WriteFile(settingsFile, []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	handler := NewHandler(failingAuthenticator{err: errors.New("storage unavailable")}, "local-admin-token", nil, settingsFile, "", "", "test-version")
	oldOutput := log.Writer()
	log.SetOutput(io.Discard)
	t.Cleanup(func() { log.SetOutput(oldOutput) })

	login := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(`{"loginname":"alice","password":"secret"}`))
	loginResponse := httptest.NewRecorder()
	handler.ServeHTTP(loginResponse, login)
	if loginResponse.Code != http.StatusInternalServerError {
		t.Fatalf("POST /login status = %d, want 500", loginResponse.Code)
	}

	for _, path := range []string{"/whoami"} {
		request := httptest.NewRequest(http.MethodGet, path, nil)
		request.Header.Set("Authorization", "Bearer token")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusInternalServerError {
			t.Errorf("GET %s status = %d, want 500", path, response.Code)
		}
	}
	newUser := httptest.NewRequest(http.MethodPost, "/newuser", strings.NewReader(
		`{"token":"local-admin-token","username":"bob","password":"secret"}`,
	))
	newUserResponse := httptest.NewRecorder()
	handler.ServeHTTP(newUserResponse, newUser)
	if newUserResponse.Code != http.StatusInternalServerError {
		t.Errorf("POST /newuser status = %d, want 500", newUserResponse.Code)
	}
}

func TestWriteJSONLogsWriterError(t *testing.T) {
	oldOutput := log.Writer()
	log.SetOutput(io.Discard)
	t.Cleanup(func() { log.SetOutput(oldOutput) })

	writeJSON(failingResponseWriter{header: make(http.Header)}, http.StatusOK, map[string]string{"ok": "true"})
}

type failingAuthenticator struct {
	err error
}

func (a failingAuthenticator) Login(string, string) (string, error) {
	return "", a.err
}

func (a failingAuthenticator) LoginWithGoogle(ctx context.Context, idToken, googleClientID string) (string, error) {
	return "", a.err
}

func (a failingAuthenticator) WhoAmI(string) (string, error) {
	return "", a.err
}

func (a failingAuthenticator) AddUser(string, string) error {
	return a.err
}

func (a failingAuthenticator) ListUsers() []string {
	return nil
}

type failingResponseWriter struct {
	header http.Header
}

func (w failingResponseWriter) Header() http.Header {
	return w.header
}

func (failingResponseWriter) WriteHeader(int) {}

func (failingResponseWriter) Write([]byte) (int, error) {
	return 0, errors.New("write failed")
}

func newTestHandler(t *testing.T) http.Handler {
	t.Helper()
	tempDir := t.TempDir()
	passwordHash, err := bcrypt.GenerateFromPassword([]byte("secret"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	loginFile := filepath.Join(tempDir, "logins.json")
	loginData, err := json.Marshal(map[string]map[string]string{
		"users": {"alice": string(passwordHash)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(loginFile, loginData, 0600); err != nil {
		t.Fatal(err)
	}
	authenticator, err := auth.NewService(loginFile, filepath.Join(tempDir, "access_tokens"))
	if err != nil {
		t.Fatal(err)
	}
	datastoreService, err := datastore.NewService(filepath.Join(tempDir, "datastores"))
	if err != nil {
		t.Fatal(err)
	}
	settingsFile := filepath.Join(tempDir, "settings.json")
	if err := os.WriteFile(settingsFile, []byte(`{"port":8080,"admin_url":"http://127.0.0.1:9180/apisix/admin","upstream_addr":"","upstream_id":"go-time-upstream","log_requests":false}`), 0600); err != nil {
		t.Fatal(err)
	}
	newTestHandlerSettingsFile = settingsFile
	return NewHandler(authenticator, "local-admin-token", datastoreService, settingsFile, "", "", "test-version")
}

func newTestHandlerWithSQL(t *testing.T) (http.Handler, string) {
	t.Helper()
	tempDir := t.TempDir()
	passwordHash, err := bcrypt.GenerateFromPassword([]byte("secret"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	loginFile := filepath.Join(tempDir, "logins.json")
	loginData, err := json.Marshal(map[string]map[string]string{
		"users": {"alice": string(passwordHash)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(loginFile, loginData, 0600); err != nil {
		t.Fatal(err)
	}
	authenticator, err := auth.NewService(loginFile, filepath.Join(tempDir, "access_tokens"))
	if err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(tempDir, "test.db")
	datastoreService, err := datastore.NewSQLService(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	settingsFile := filepath.Join(tempDir, "settings.json")
	if err := os.WriteFile(settingsFile, []byte(`{"port":8080,"admin_url":"http://127.0.0.1:9180/apisix/admin","upstream_addr":"","upstream_id":"go-time-upstream","log_requests":false}`), 0600); err != nil {
		t.Fatal(err)
	}
	newTestHandlerSettingsFile = settingsFile
	return NewHandler(authenticator, "local-admin-token", datastoreService, settingsFile, "", "", "test-version"), dbPath
}
