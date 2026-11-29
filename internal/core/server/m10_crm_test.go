package server_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sindinyellow/sealo/internal/config"
	"github.com/sindinyellow/sealo/internal/core/identity"
	"github.com/sindinyellow/sealo/internal/core/server"
	"github.com/sindinyellow/sealo/internal/model"
)

func TestM10_CustomerCRMWorkflow(t *testing.T) {
	tmpDir := t.TempDir()
	cfg := &config.Config{
		HTTPAddr:   ":0",
		DataDir:    tmpDir,
		DBDriver:   "sqlite",
		DBDSN:      filepath.Join(tmpDir, "m10_sealo.db"),
		WAStoreDSN: filepath.Join(tmpDir, "m10_wa.db"),
		JWTSecret:  "m10-test-secret-key-at-least-32-bytes!!",
	}

	db, err := model.OpenDB(cfg.DBDriver, cfg.DBDSN)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = model.CloseDB(db) })

	srv := server.New(cfg, db)
	t.Cleanup(func() { _ = srv.Close() })
	r := srv.Router()

	// 1. Bootstrap workspace admin
	initBody, _ := json.Marshal(map[string]string{
		"company_name": "海象外贸科技",
		"username":     "boss",
		"display_name": "陈总",
		"password":     "boss123456",
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/bootstrap/init", bytes.NewReader(initBody))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("bootstrap failed: %d %s", rec.Code, rec.Body.String())
	}
	var initResp struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &initResp)
	adminAuth := "Bearer " + initResp.Token

	// 2. Create an agent user & log in as agent to verify 403 RBAC isolation
	createAgentBody, _ := json.Marshal(map[string]string{
		"username":     "sales1",
		"display_name": "张三",
		"password":     "sales123456",
		"role":         "agent",
		"group_name":   "拉美一组",
	})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/users", bytes.NewReader(createAgentBody))
	req.Header.Set("Authorization", adminAuth)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create agent failed: %d %s", rec.Code, rec.Body.String())
	}
	var userResp struct {
		User model.User `json:"user"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &userResp)
	agentUser := userResp.User

	loginBody, _ := json.Marshal(map[string]string{
		"username": "sales1",
		"password": "sales123456",
	})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(loginBody))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("agent login failed: %d %s", rec.Code, rec.Body.String())
	}
	var loginResp struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &loginResp)
	agentAuth := "Bearer " + loginResp.Token

	// 3. Agent must receive 403 Forbidden on all 3 /api/v1/crm/* endpoints
	agentChecks := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPost, "/api/v1/crm/contacts", `{"primary_phone":"+5511987652099"}`},
		{http.MethodPost, "/api/v1/crm/contacts/batch", `{"contact_ids":[1],"action":"release_pool"}`},
		{http.MethodGet, "/api/v1/crm/contacts/export.csv", ""},
	}
	for _, chk := range agentChecks {
		var rBody *bytes.Reader
		if chk.body != "" {
			rBody = bytes.NewReader([]byte(chk.body))
		} else {
			rBody = bytes.NewReader(nil)
		}
		req = httptest.NewRequest(chk.method, chk.path, rBody)
		req.Header.Set("Authorization", agentAuth)
		if chk.body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		rec = httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for agent on %s %s, got %d %s", chk.method, chk.path, rec.Code, rec.Body.String())
		}
	}

	// 4. Admin creates a pre-registered contact with formatted Brazil phone, tags & notes
	createCrmBody, _ := json.Marshal(map[string]any{
		"display_name":  "Carlos Expo",
		"primary_phone": "+55 (11) 98765-2099",
		"email":         "carlos@expo-br.com",
		"owner_user_id": agentUser.ID,
		"stage":         "quoted",
		"qual_status":   "valid",
		"tags":          []string{"重点客户", "大额采购"},
		"notes":         "广交会名片预录入 | Expo Brasil Ltda | MOQ 1000 pcs",
	})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/crm/contacts", bytes.NewReader(createCrmBody))
	req.Header.Set("Authorization", adminAuth)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("admin create crm contact failed: %d %s", rec.Code, rec.Body.String())
	}
	var crmCreateResp struct {
		Contact model.Contact `json:"contact"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &crmCreateResp)
	created := crmCreateResp.Contact
	if created.ID == 0 || created.PrimaryPhone != "+5511987652099" || created.CountryCode != "BR" || created.Timezone != "America/Sao_Paulo" {
		t.Fatalf("unexpected created contact enrichment: %+v", created)
	}
	if created.OwnerUserID == nil || *created.OwnerUserID != agentUser.ID {
		t.Fatalf("expected owner_user_id=%d, got %+v", agentUser.ID, created.OwnerUserID)
	}

	// Duplicate phone must return 409 Conflict
	req = httptest.NewRequest(http.MethodPost, "/api/v1/crm/contacts", bytes.NewReader(createCrmBody))
	req.Header.Set("Authorization", adminAuth)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 Conflict for duplicate phone, got %d %s", rec.Code, rec.Body.String())
	}

	// 5. Anti-poaching merge verification: inbound event on same phone merges into pre-created contact and preserves owner
	merged, err := identity.ResolveOrMerge(db, identity.ResolveInput{
		PNJID:    "5511987652099@s.whatsapp.net",
		LIDJID:   "88776655443322@lid",
		PushName: "Carlos Expo WA",
	})
	if err != nil {
		t.Fatalf("resolve or merge failed: %v", err)
	}
	if merged.ID != created.ID {
		t.Fatalf("expected inbound PN+LID to merge onto pre-created contact ID %d, got %d", created.ID, merged.ID)
	}
	if merged.OwnerUserID == nil || *merged.OwnerUserID != agentUser.ID {
		t.Fatalf("expected merged contact to retain pre-assigned owner %d, got %+v", agentUser.ID, merged.OwnerUserID)
	}

	// 6. Batch governance operations + DB verification
	batchSteps := []struct {
		name string
		body map[string]any
	}{
		{"update_stage", map[string]any{"contact_ids": []uint{created.ID}, "action": "update_stage", "stage": "negotiating"}},
		{"update_qual_key", map[string]any{"contact_ids": []uint{created.ID}, "action": "update_qual", "qual_status": "key"}},
		{"update_qual_pending_compat", map[string]any{"contact_ids": []uint{created.ID}, "action": "update_qual", "qual_status": "pending"}},
		{"update_qual_nurture", map[string]any{"contact_ids": []uint{created.ID}, "action": "update_qual", "qual_status": "nurture"}},
		{"add_tags", map[string]any{"contact_ids": []uint{created.ID}, "action": "add_tags", "tags": []string{"老客复购"}}},
		{"remove_tags", map[string]any{"contact_ids": []uint{created.ID}, "action": "remove_tags", "tags": []string{"重点客户"}}},
		{"release_pool", map[string]any{"contact_ids": []uint{created.ID}, "action": "release_pool"}},
	}
	for _, step := range batchSteps {
		raw, _ := json.Marshal(step.body)
		req = httptest.NewRequest(http.MethodPost, "/api/v1/crm/contacts/batch", bytes.NewReader(raw))
		req.Header.Set("Authorization", adminAuth)
		req.Header.Set("Content-Type", "application/json")
		rec = httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("batch %s failed: %d %s", step.name, rec.Code, rec.Body.String())
		}
	}

	var afterRelease model.Contact
	if err := db.First(&afterRelease, created.ID).Error; err != nil {
		t.Fatalf("reload contact after release_pool: %v", err)
	}
	if afterRelease.OwnerUserID != nil {
		t.Fatalf("expected owner_user_id to be nil after release_pool, got %v", *afterRelease.OwnerUserID)
	}
	if afterRelease.Stage != "negotiating" || afterRelease.QualStatus != "nurture" {
		t.Fatalf("unexpected stage/qual after batch updates: stage=%s qual=%s", afterRelease.Stage, afterRelease.QualStatus)
	}

	// Re-assign back to agent via batch assign
	assignRaw, _ := json.Marshal(map[string]any{
		"contact_ids":    []uint{created.ID},
		"action":         "assign",
		"target_user_id": agentUser.ID,
	})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/crm/contacts/batch", bytes.NewReader(assignRaw))
	req.Header.Set("Authorization", adminAuth)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("batch assign failed: %d %s", rec.Code, rec.Body.String())
	}

	// Check system follow-ups created on timeline
	req = httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/contacts/%d/timeline", created.ID), nil)
	req.Header.Set("Authorization", adminAuth)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("get timeline failed: %d %s", rec.Code, rec.Body.String())
	}
	var tlResp struct {
		FollowUps []model.ContactFollowUp `json:"follow_ups"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &tlResp)
	if len(tlResp.FollowUps) < 6 {
		t.Fatalf("expected >= 6 system follow-up audit logs, got %d", len(tlResp.FollowUps))
	}

	// 7. Export UTF-8 BOM CSV
	req = httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/crm/contacts/export.csv?ids=%d", created.ID), nil)
	req.Header.Set("Authorization", adminAuth)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("export csv failed: %d %s", rec.Code, rec.Body.String())
	}
	csvBytes := rec.Body.Bytes()
	if len(csvBytes) < 3 || csvBytes[0] != 0xEF || csvBytes[1] != 0xBB || csvBytes[2] != 0xBF {
		t.Fatalf("expected UTF-8 BOM prefix on exported CSV")
	}
	csvText := string(csvBytes[3:])
	for _, want := range []string{"Carlos Expo", "+5511987652099", "Expo Brasil Ltda", "1000 pcs", "张三", "老客复购"} {
		if !strings.Contains(csvText, want) {
			t.Fatalf("exported CSV missing expected token %q in:\n%s", want, csvText)
		}
	}

	// 8. Inbound WhatsApp visitor must ONLY appear in Inbox (/api/v1/contacts), NOT in CRM (/api/v1/contacts?scope=crm or CSV export)
	visitor, err := identity.ResolveOrMerge(db, identity.ResolveInput{
		PNJID:    "525512345678@s.whatsapp.net",
		PushName: "陌生询盘 Luis",
	})
	if err != nil {
		t.Fatalf("resolve inbound visitor failed: %v", err)
	}
	if visitor.IsCRMArchived {
		t.Fatalf("expected newly resolved inbound visitor to have IsCRMArchived=false")
	}

	// Even if agent qualifies visitor as "valid" in Inbox, it still must NOT auto-enroll into CRM
	qualPatch, _ := json.Marshal(map[string]any{"qual_status": "valid"})
	req = httptest.NewRequest(http.MethodPatch, fmt.Sprintf("/api/v1/contacts/%d", visitor.ID), bytes.NewReader(qualPatch))
	req.Header.Set("Authorization", agentAuth)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("qualify visitor in inbox failed: %d %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/contacts", nil)
	req.Header.Set("Authorization", adminAuth)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	var inboxListResp struct {
		Contacts []model.Contact `json:"contacts"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &inboxListResp)
	foundInInbox := false
	for _, ct := range inboxListResp.Contacts {
		if ct.ID == visitor.ID && !ct.IsCRMArchived {
			foundInInbox = true
		}
	}
	if !foundInInbox {
		t.Fatalf("expected unarchived visitor %d in Inbox list", visitor.ID)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/contacts?scope=crm", nil)
	req.Header.Set("Authorization", adminAuth)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	var crmListResp struct {
		Contacts []model.Contact `json:"contacts"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &crmListResp)
	for _, ct := range crmListResp.Contacts {
		if ct.ID == visitor.ID {
			t.Fatalf("unarchived visitor %d must NOT appear in scope=crm", visitor.ID)
		}
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/crm/contacts/export.csv", nil)
	req.Header.Set("Authorization", adminAuth)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if strings.Contains(rec.Body.String(), "+525512345678") {
		t.Fatalf("unarchived visitor must NOT be included in CRM CSV export")
	}

	// 9. Agent explicitly clicks "+ 建档入库" (POST /api/v1/contacts/:id/crm-archive) -> promotes visitor into CRM
	enrollReqBody, _ := json.Marshal(map[string]any{
		"archived":     true,
		"display_name": "墨西哥采购商 Luis",
		"stage":        "following",
	})
	req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/contacts/%d/crm-archive", visitor.ID), bytes.NewReader(enrollReqBody))
	req.Header.Set("Authorization", agentAuth)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("agent enroll visitor into CRM failed: %d %s", rec.Code, rec.Body.String())
	}

	// Agent attempting to remove from CRM must get 403 Forbidden
	unenrollBody, _ := json.Marshal(map[string]any{"archived": false})
	req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/contacts/%d/crm-archive", visitor.ID), bytes.NewReader(unenrollBody))
	req.Header.Set("Authorization", agentAuth)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when agent tries to remove contact from CRM, got %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/contacts?scope=crm", nil)
	req.Header.Set("Authorization", adminAuth)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	crmListResp.Contacts = nil
	_ = json.Unmarshal(rec.Body.Bytes(), &crmListResp)
	foundInCRM := false
	for _, ct := range crmListResp.Contacts {
		if ct.ID == visitor.ID && ct.IsCRMArchived && ct.DisplayName == "墨西哥采购商 Luis" {
			foundInCRM = true
		}
	}
	if !foundInCRM {
		t.Fatalf("expected enrolled visitor %d to appear in scope=crm", visitor.ID)
	}

	// 10. Admin batch removes visitor from CRM (chat history preserved), then manual CRM creation upgrades same Contact.ID
	removeBatchRaw, _ := json.Marshal(map[string]any{
		"contact_ids": []uint{visitor.ID},
		"action":      "remove_crm",
	})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/crm/contacts/batch", bytes.NewReader(removeBatchRaw))
	req.Header.Set("Authorization", adminAuth)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("batch remove_crm failed: %d %s", rec.Code, rec.Body.String())
	}

	// Confirm removed from CRM, still visible in Inbox
	req = httptest.NewRequest(http.MethodGet, "/api/v1/contacts?scope=crm", nil)
	req.Header.Set("Authorization", adminAuth)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	crmListResp.Contacts = nil
	_ = json.Unmarshal(rec.Body.Bytes(), &crmListResp)
	for _, ct := range crmListResp.Contacts {
		if ct.ID == visitor.ID {
			t.Fatalf("expected removed contact %d to disappear from scope=crm", visitor.ID)
		}
	}

	// Admin pre-registers the same phone via POST /api/v1/crm/contacts -> must upgrade in-place (not 409)
	upgradeBody, _ := json.Marshal(map[string]any{
		"display_name":  "Luis · 墨西哥正式客户",
		"primary_phone": "+52 55 1234 5678",
		"owner_user_id": agentUser.ID,
		"stage":         "quoted",
	})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/crm/contacts", bytes.NewReader(upgradeBody))
	req.Header.Set("Authorization", adminAuth)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 when upgrading unarchived visitor via CRM create, got %d %s", rec.Code, rec.Body.String())
	}
	var upgradeResp struct {
		Contact           model.Contact `json:"contact"`
		UpgradedFromInbox bool          `json:"upgraded_from_inbox"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &upgradeResp)
	if !upgradeResp.UpgradedFromInbox || upgradeResp.Contact.ID != visitor.ID || !upgradeResp.Contact.IsCRMArchived {
		t.Fatalf("unexpected upgrade response: %+v", upgradeResp)
	}

	// 11. LID+PN merge check: merging a separate unarchived LID contact into an archived PN contact preserves IsCRMArchived=true
	if !merged.IsCRMArchived {
		t.Fatalf("expected merged pre-created contact %d to remain IsCRMArchived=true", merged.ID)
	}

	// 12. Read-only CRM inspection (?peek=1) must return timeline messages/follow-ups without clearing unread_count
	peekChannel := model.WAChannel{
		Name:        "Peek Test Main",
		ChannelType: model.ChannelTypePersonalQR,
		ShareMode:   model.ShareModeMain,
		Status:      model.ChannelStatusOnline,
	}
	if err := db.Create(&peekChannel).Error; err != nil {
		t.Fatalf("create peek channel: %v", err)
	}
	peekConv := model.Conversation{
		ContactID:      visitor.ID,
		ChannelID:      peekChannel.ID,
		AssignedUserID: &agentUser.ID,
		UnreadCount:    3,
		LastMsgPreview: "Hello price please",
		Status:         "open",
	}
	if err := db.Create(&peekConv).Error; err != nil {
		t.Fatalf("create peek conversation: %v", err)
	}
	peekMsg := model.Message{
		ConversationID: peekConv.ID,
		ContactID:      visitor.ID,
		ChannelID:      peekChannel.ID,
		Direction:      "in",
		Source:         "customer",
		MsgType:        "text",
		Content:        "Hello price please",
		AckStatus:      "delivered",
		SentAt:         time.Now(),
	}
	if err := db.Create(&peekMsg).Error; err != nil {
		t.Fatalf("create peek message: %v", err)
	}

	req = httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/contacts/%d/timeline?peek=1", visitor.ID), nil)
	req.Header.Set("Authorization", adminAuth)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("get timeline peek=1 failed: %d %s", rec.Code, rec.Body.String())
	}
	var peekResp struct {
		Messages  []model.Message         `json:"messages"`
		FollowUps []model.ContactFollowUp `json:"follow_ups"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &peekResp)
	if len(peekResp.Messages) == 0 {
		t.Fatalf("expected timeline peek=1 response to include messages")
	}
	if len(peekResp.FollowUps) == 0 {
		t.Fatalf("expected timeline peek=1 response to include follow_ups")
	}
	var reloadedConv model.Conversation
	if err := db.First(&reloadedConv, peekConv.ID).Error; err != nil {
		t.Fatalf("reload peek conversation: %v", err)
	}
	if reloadedConv.UnreadCount != 3 {
		t.Fatalf("expected peek=1 to preserve unread_count=3, got %d", reloadedConv.UnreadCount)
	}

	// Normal timeline request without peek=1 clears unread_count to 0
	req = httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/contacts/%d/timeline", visitor.ID), nil)
	req.Header.Set("Authorization", adminAuth)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("get timeline without peek failed: %d %s", rec.Code, rec.Body.String())
	}
	if err := db.First(&reloadedConv, peekConv.ID).Error; err != nil {
		t.Fatalf("reload conversation after non-peek timeline: %v", err)
	}
	if reloadedConv.UnreadCount != 0 {
		t.Fatalf("expected non-peek timeline to clear unread_count=0, got %d", reloadedConv.UnreadCount)
	}
}
