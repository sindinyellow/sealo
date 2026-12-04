package copilot

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/sindinyellow/sealo/internal/core/inbox"
	"github.com/sindinyellow/sealo/internal/core/ws"
	"github.com/sindinyellow/sealo/internal/model"
)

type blockingFakeTransport struct {
	blockFirst atomic.Bool
	enteredCh  chan struct{}
	releaseCh  chan struct{}
	errToRet   error

	mu    sync.Mutex
	sends []string
}

func newBlockingFakeTransport(block bool, errToRet error) *blockingFakeTransport {
	b := &blockingFakeTransport{
		enteredCh: make(chan struct{}),
		releaseCh: make(chan struct{}),
		errToRet:  errToRet,
	}
	b.blockFirst.Store(block)
	return b
}

func (b *blockingFakeTransport) SendChannelText(_ context.Context, _ model.WAChannel, _ uint, _ string, text string) (string, error) {
	b.mu.Lock()
	idx := len(b.sends) + 1
	b.sends = append(b.sends, text)
	b.mu.Unlock()

	if idx == 1 && b.blockFirst.Load() {
		close(b.enteredCh)
		<-b.releaseCh
	}
	if b.errToRet != nil {
		return "", b.errToRet
	}
	return "FAKE-WA-MSG", nil
}

func (b *blockingFakeTransport) count() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.sends)
}

func setupCopilotTestEnv(t *testing.T, tr inbox.TextTransport) (*gorm.DB, *Service, *model.User, *model.Contact, *model.WAChannel) {
	t.Helper()
	db, err := model.OpenDB("sqlite", filepath.Join(t.TempDir(), "copilot_test.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = model.CloseDB(db) })

	user := model.User{
		Username:    "Boss",
		DisplayName: "Boss",
		Role:        model.RoleAdmin,
		IsActive:    true,
	}
	if err := db.Create(&user).Error; err != nil {
		t.Fatalf("create user: %v", err)
	}
	ch := model.WAChannel{
		Name:         "MainQR",
		ChannelType:  model.ChannelTypePersonalQR,
		ShareMode:    model.ShareModeMain,
		JID:          "8613800001111@s.whatsapp.net",
		Phone:        "+8613800001111",
		Status:       model.ChannelStatusOnline,
		CircuitState: model.CircuitClosed,
	}
	if err := db.Create(&ch).Error; err != nil {
		t.Fatalf("create channel: %v", err)
	}
	ct := model.Contact{
		DisplayName:          "Global Buyer",
		PrimaryPhone:         "+14155550123",
		CountryCode:          "US",
		OwnerUserID:          &user.ID,
		FirstSourceChannelID: &ch.ID,
		Stage:                "following",
	}
	if err := db.Create(&ct).Error; err != nil {
		t.Fatalf("create contact: %v", err)
	}
	db.Create(&model.ContactIdentity{
		ContactID: ct.ID,
		IDType:    "pn_jid",
		IDValue:   "14155550123@s.whatsapp.net",
		RawPhone:  "+14155550123",
	})

	pipe := inbox.NewPipeline(db, ws.NewHub())
	pipe.SetTextTransport(tr)
	t.Cleanup(pipe.Close)

	svc := NewService(db, pipe, ws.NewHub(), nil)
	return db, svc, &user, &ct, &ch
}

func seedPendingDraft(t *testing.T, db *gorm.DB, user *model.User, ct *model.Contact, ch *model.WAChannel) model.AIPendingDraft {
	t.Helper()
	d := model.AIPendingDraft{
		SessionKey:   DefaultWorkbenchSessionKey(user.ID),
		UserID:       user.ID,
		ContactID:    ct.ID,
		ContactName:  ct.DisplayName,
		ChannelID:    ch.ID,
		ChannelName:  ch.Name,
		TargetLang:   "English",
		ChineseDraft: "报价已更新，请查收",
		FinalText:    "Updated quotation attached.",
		Status:       model.DraftStatusPending,
		ExpiresAt:    time.Now().Add(30 * time.Minute),
	}
	if err := db.Create(&d).Error; err != nil {
		t.Fatalf("create draft: %v", err)
	}
	return d
}

func TestDraftConfirmConcurrencyCancelAndPersistenceSafety(t *testing.T) {
	t.Run("concurrent_confirm_sends_exactly_once", func(t *testing.T) {
		tr := newBlockingFakeTransport(true, nil)
		db, svc, user, ct, ch := setupCopilotTestEnv(t, tr)
		draft := seedPendingDraft(t, db, user, ct, ch)

		const workers = 8
		var wg sync.WaitGroup
		var okCnt, conflictCnt atomic.Int32
		for i := 0; i < workers; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, sentMsg, _, err := svc.ConfirmDraft(context.Background(), user, draft.ID)
				if err == nil && sentMsg != nil {
					okCnt.Add(1)
				} else if errors.Is(err, ErrDraftConflict) {
					conflictCnt.Add(1)
				} else {
					t.Errorf("unexpected error from ConfirmDraft race: %v", err)
				}
			}()
		}

		// Wait until the single winning goroutine is inside blockingFakeTransport
		<-tr.enteredCh
		// Give peers time to attempt claiming and fail on sending state before releasing transport
		time.Sleep(40 * time.Millisecond)
		if tr.count() != 1 {
			t.Fatalf("expected exactly 1 in-flight transport send, got %d", tr.count())
		}
		close(tr.releaseCh)
		wg.Wait()

		if okCnt.Load() != 1 || conflictCnt.Load() != workers-1 {
			t.Fatalf("expected 1 success and %d conflicts, got ok=%d conflict=%d", workers-1, okCnt.Load(), conflictCnt.Load())
		}
		if tr.count() != 1 {
			t.Fatalf("expected total transport sends=1, got %d", tr.count())
		}

		var fresh model.AIPendingDraft
		db.First(&fresh, draft.ID)
		if fresh.Status != model.DraftStatusSent || fresh.SentMessageID == nil {
			t.Fatalf("expected draft status=sent with sent_message_id, got %+v", fresh)
		}
		var boundMsg model.Message
		if err := db.First(&boundMsg, *fresh.SentMessageID).Error; err != nil {
			t.Fatalf("load bound message: %v", err)
		}
		if boundMsg.CopilotDraftID == nil || *boundMsg.CopilotDraftID != draft.ID {
			t.Fatalf("expected persisted message copilot_draft_id=%d, got %+v", draft.ID, boundMsg.CopilotDraftID)
		}
	})

	t.Run("cancel_during_in_flight_confirm_fails_with_conflict", func(t *testing.T) {
		tr := newBlockingFakeTransport(true, nil)
		db, svc, user, ct, ch := setupCopilotTestEnv(t, tr)
		draft := seedPendingDraft(t, db, user, ct, ch)

		confirmErrCh := make(chan error, 1)
		go func() {
			_, _, _, err := svc.ConfirmDraft(context.Background(), user, draft.ID)
			confirmErrCh <- err
		}()

		<-tr.enteredCh

		// Cancel attempts to race while outbound delivery is in progress
		_, cancelMsg, cancelErr := svc.CancelDraft(user, draft.ID)
		if !errors.Is(cancelErr, ErrDraftConflict) {
			t.Fatalf("expected ErrDraftConflict when cancelling sending draft, got err=%v msg=%v", cancelErr, cancelMsg)
		}

		// ClearSession must also refuse to delete session while draft is sending
		if clearErr := svc.ClearSession(user, DefaultWorkbenchSessionKey(user.ID)); !errors.Is(clearErr, ErrDraftConflict) {
			t.Fatalf("expected ClearSession ErrDraftConflict during sending draft, got %v", clearErr)
		}

		// Creating a replacement draft via prepare_or_send_reply must NOT expire or clobber the sending draft
		rt := &toolRuntime{
			svc:          svc,
			user:         user,
			sessionKey:   DefaultWorkbenchSessionKey(user.ID),
			entryChannel: model.AIEntryWorkbench,
		}
		rawArgs, _ := json.Marshal(map[string]any{
			"contact_id":       ct.ID,
			"chinese_message":  "Hello replacement",
			"target_lang":      model.OutboundLangRaw,
			"send_immediately": false,
		})
		if _, err := rt.handlePrepareOrSendReply(context.Background(), rawArgs); err != nil {
			t.Fatalf("replacement prepare_or_send_reply failed: %v", err)
		}

		close(tr.releaseCh)
		if err := <-confirmErrCh; err != nil {
			t.Fatalf("expected original ConfirmDraft to succeed, got %v", err)
		}

		var orig model.AIPendingDraft
		db.First(&orig, draft.ID)
		if orig.Status != model.DraftStatusSent {
			t.Fatalf("expected original draft status=sent, got %q", orig.Status)
		}
		if tr.count() != 1 {
			t.Fatalf("expected 1 transport send, got %d", tr.count())
		}
	})

	t.Run("cancel_before_confirm_prevents_outbound_send", func(t *testing.T) {
		tr := newBlockingFakeTransport(false, nil)
		db, svc, user, ct, ch := setupCopilotTestEnv(t, tr)
		draft := seedPendingDraft(t, db, user, ct, ch)

		if _, _, err := svc.CancelDraft(user, draft.ID); err != nil {
			t.Fatalf("CancelDraft failed: %v", err)
		}
		_, _, _, err := svc.ConfirmDraft(context.Background(), user, draft.ID)
		if !errors.Is(err, ErrDraftConflict) {
			t.Fatalf("expected ErrDraftConflict confirming cancelled draft, got %v", err)
		}
		if tr.count() != 0 {
			t.Fatalf("cancelled draft must NEVER hit transport, count=%d", tr.count())
		}
	})

	t.Run("uncertain_transport_error_locks_draft_delivery_unknown_and_allows_clear_without_resend", func(t *testing.T) {
		tr := newBlockingFakeTransport(true, errors.New("upstream gateway timeout (uncertain delivery)"))
		db, svc, user, ct, ch := setupCopilotTestEnv(t, tr)
		draft := seedPendingDraft(t, db, user, ct, ch)
		db.Create(&model.AICopilotMessage{
			SessionKey: draft.SessionKey,
			UserID:     user.ID,
			Role:       "assistant",
			Content:    "Draft ready",
			DraftID:    &draft.ID,
			CreatedAt:  time.Now(),
		})

		errCh := make(chan error, 1)
		go func() {
			_, _, _, err := svc.ConfirmDraft(context.Background(), user, draft.ID)
			errCh <- err
		}()
		<-tr.enteredCh
		close(tr.releaseCh)

		if err := <-errCh; err == nil {
			t.Fatalf("expected transport error from ConfirmDraft")
		}

		var fresh model.AIPendingDraft
		db.First(&fresh, draft.ID)
		if fresh.Status != model.DraftStatusDeliveryUnknown || fresh.DeliveryError == "" {
			t.Fatalf("expected draft status=delivery_unknown with delivery_error after transport error, got %+v", fresh)
		}

		// Second confirm attempt and cancel MUST be rejected without invoking transport again
		_, _, _, retryErr := svc.ConfirmDraft(context.Background(), user, draft.ID)
		if !errors.Is(retryErr, ErrDraftConflict) {
			t.Fatalf("expected ErrDraftConflict on retrying delivery_unknown draft, got %v", retryErr)
		}
		if _, _, cancelErr := svc.CancelDraft(user, draft.ID); !errors.Is(cancelErr, ErrDraftConflict) {
			t.Fatalf("expected ErrDraftConflict on cancelling delivery_unknown draft, got %v", cancelErr)
		}
		if tr.count() != 1 {
			t.Fatalf("delivery_unknown draft must never auto-resend, transport count=%d", tr.count())
		}

		// ClearSession MUST succeed once draft moved out of 'sending' into 'delivery_unknown'
		if err := svc.ClearSession(user, DefaultWorkbenchSessionKey(user.ID)); err != nil {
			t.Fatalf("expected ClearSession to succeed after delivery_unknown lock, got %v", err)
		}
		var msgCnt int64
		db.Model(&model.AICopilotMessage{}).Where("session_key = ? AND user_id = ?", draft.SessionKey, user.ID).Count(&msgCnt)
		if msgCnt != 0 {
			t.Fatalf("expected copilot messages cleared, remaining=%d", msgCnt)
		}
	})

	t.Run("post_send_db_persist_failure_recovers_and_never_resends", func(t *testing.T) {
		// Subcase A: updating to 'sent' fails, fallback persists 'delivery_unknown' + sent_message_id -> clearable & reconcilable
		tr := newBlockingFakeTransport(true, nil)
		db, svc, user, ct, ch := setupCopilotTestEnv(t, tr)
		draft := seedPendingDraft(t, db, user, ct, ch)
		db.Create(&model.AICopilotMessage{
			SessionKey: draft.SessionKey,
			UserID:     user.ID,
			Role:       "assistant",
			Content:    "Draft ready",
			DraftID:    &draft.ID,
			CreatedAt:  time.Now(),
		})

		stmt := &gorm.Statement{DB: db}
		if err := stmt.Parse(&model.AIPendingDraft{}); err != nil {
			t.Fatalf("parse draft schema: %v", err)
		}
		if err := db.Exec(`CREATE TRIGGER fail_sent_status BEFORE UPDATE ON ` + stmt.Schema.Table + ` WHEN NEW.status = 'sent' BEGIN SELECT RAISE(ABORT, 'injected_post_send_save_fail'); END;`).Error; err != nil {
			t.Fatalf("create trigger: %v", err)
		}

		type confirmRes struct {
			msg *model.Message
			err error
		}
		resCh := make(chan confirmRes, 1)
		go func() {
			_, msg, _, err := svc.ConfirmDraft(context.Background(), user, draft.ID)
			resCh <- confirmRes{msg: msg, err: err}
		}()

		<-tr.enteredCh
		close(tr.releaseCh)
		res := <-resCh

		if res.err == nil || res.msg == nil {
			t.Fatalf("expected persistence error + non-nil sentMsg, got err=%v msg=%v", res.err, res.msg)
		}

		var fresh model.AIPendingDraft
		db.First(&fresh, draft.ID)
		if fresh.Status != model.DraftStatusDeliveryUnknown || fresh.SentMessageID == nil || *fresh.SentMessageID != res.msg.ID {
			t.Fatalf("expected fallback status=delivery_unknown with sent_message_id=%d, got %+v", res.msg.ID, fresh)
		}

		if _, _, _, retryErr := svc.ConfirmDraft(context.Background(), user, draft.ID); !errors.Is(retryErr, ErrDraftConflict) {
			t.Fatalf("expected ErrDraftConflict on re-confirm after persist failure, got %v", retryErr)
		}
		if _, _, cancelErr := svc.CancelDraft(user, draft.ID); !errors.Is(cancelErr, ErrDraftConflict) {
			t.Fatalf("expected ErrDraftConflict on cancel after persist failure, got %v", cancelErr)
		}
		if tr.count() != 1 {
			t.Fatalf("expected strictly 1 transport send across retries, got %d", tr.count())
		}

		if err := db.Exec(`DROP TRIGGER fail_sent_status;`).Error; err != nil {
			t.Fatalf("drop trigger: %v", err)
		}
		reconciled, changed, recErr := svc.ReconcileDraft(user, draft.ID)
		if recErr != nil || !changed || reconciled.Status != model.DraftStatusSent {
			t.Fatalf("expected ReconcileDraft to recover delivery_unknown -> sent, rec=%+v changed=%v err=%v", reconciled, changed, recErr)
		}
		if err := svc.ClearSession(user, draft.SessionKey); err != nil {
			t.Fatalf("expected ClearSession to succeed after recovery, got %v", err)
		}

		// Subcase B: ALL updates on ai_pending_drafts fail after send -> stays 'sending' until DB recovers, then ListMessages/ClearSession reconcile -> 'sent'
		tr2 := newBlockingFakeTransport(true, nil)
		db2, svc2, user2, ct2, ch2 := setupCopilotTestEnv(t, tr2)
		draft2 := seedPendingDraft(t, db2, user2, ct2, ch2)
		db2.Create(&model.AICopilotMessage{
			SessionKey: draft2.SessionKey,
			UserID:     user2.ID,
			Role:       "assistant",
			Content:    "Draft 2 ready",
			DraftID:    &draft2.ID,
			CreatedAt:  time.Now(),
		})
		if err := db2.Exec(`CREATE TRIGGER fail_all_draft_updates BEFORE UPDATE ON ` + stmt.Schema.Table + ` WHEN OLD.status = 'sending' BEGIN SELECT RAISE(ABORT, 'injected_total_update_fail'); END;`).Error; err != nil {
			t.Fatalf("create full block trigger: %v", err)
		}
		resCh2 := make(chan confirmRes, 1)
		go func() {
			_, msg, _, err := svc2.ConfirmDraft(context.Background(), user2, draft2.ID)
			resCh2 <- confirmRes{msg: msg, err: err}
		}()
		<-tr2.enteredCh
		close(tr2.releaseCh)
		res2 := <-resCh2
		if res2.err == nil || res2.msg == nil {
			t.Fatalf("expected error + sentMsg on total update failure, got err=%v msg=%v", res2.err, res2.msg)
		}

		if _, _, _, retryErr := svc2.ConfirmDraft(context.Background(), user2, draft2.ID); !errors.Is(retryErr, ErrDraftConflict) {
			t.Fatalf("expected ErrDraftConflict while stuck in sending, got %v", retryErr)
		}
		if tr2.count() != 1 {
			t.Fatalf("expected strictly 1 transport send, got %d", tr2.count())
		}

		// Drop trigger -> ListMessages & ClearSession must automatically reconcile sending -> sent and allow clear
		if err := db2.Exec(`DROP TRIGGER fail_all_draft_updates;`).Error; err != nil {
			t.Fatalf("drop full trigger: %v", err)
		}
		msgs, activeDraft, listErr := svc2.ListMessages(user2, draft2.SessionKey, 20)
		if listErr != nil || activeDraft != nil || len(msgs) != 1 || msgs[0].Draft == nil || msgs[0].Draft.Status != model.DraftStatusSent {
			t.Fatalf("expected ListMessages to reconcile sending -> sent, msgs=%+v active=%v err=%v", msgs, activeDraft, listErr)
		}
		if err := svc2.ClearSession(user2, draft2.SessionKey); err != nil {
			t.Fatalf("expected ClearSession to succeed after auto-reconciliation, got %v", err)
		}
	})

	t.Run("restart_recovers_orphaned_sending_drafts_without_duplicate_send", func(t *testing.T) {
		tr := newBlockingFakeTransport(false, nil)
		db, svc, user, ct, ch := setupCopilotTestEnv(t, tr)
		t0 := time.Now().Add(-5 * time.Second)

		// Prior already-sent draft with same FinalText must NOT be confused with a newer orphan
		priorMsg := model.Message{
			ContactID:    ct.ID,
			ChannelID:    ch.ID,
			Direction:    "out",
			Source:       "ai",
			SenderUserID: &user.ID,
			MsgType:      "text",
			Content:      "Updated quotation attached.",
			AckStatus:    "sent",
			SentAt:       t0.Add(-10 * time.Second),
		}
		db.Create(&priorMsg)
		priorDraft := model.AIPendingDraft{
			SessionKey:    DefaultWorkbenchSessionKey(user.ID),
			UserID:        user.ID,
			ContactID:     ct.ID,
			ContactName:   ct.DisplayName,
			ChannelID:     ch.ID,
			ChannelName:   ch.Name,
			TargetLang:    "English",
			ChineseDraft:  "报价已更新",
			FinalText:     "Updated quotation attached.",
			Status:        model.DraftStatusSent,
			SentMessageID: &priorMsg.ID,
			ExpiresAt:     time.Now().Add(30 * time.Minute),
		}
		db.Create(&priorDraft)

		// Case A: Real ConfirmDraft sends and persists outbound message (with copilot_draft_id),
		// then draft write-back fails leaving status='sending', sent_message_id=NULL across restart.
		orphanSent := seedPendingDraft(t, db, user, ct, ch)
		stmt := &gorm.Statement{DB: db}
		if err := stmt.Parse(&model.AIPendingDraft{}); err != nil {
			t.Fatalf("parse draft schema: %v", err)
		}
		if err := db.Exec(`CREATE TRIGGER fail_restart_draft_writeback BEFORE UPDATE ON ` + stmt.Schema.Table + ` WHEN OLD.status = 'sending' BEGIN SELECT RAISE(ABORT, 'injected_crash_before_draft_writeback'); END;`).Error; err != nil {
			t.Fatalf("create trigger: %v", err)
		}
		_, persistedMsg, _, confirmErr := svc.ConfirmDraft(context.Background(), user, orphanSent.ID)
		if confirmErr == nil || persistedMsg == nil {
			t.Fatalf("expected write-back error with persisted outbound message, err=%v msg=%v", confirmErr, persistedMsg)
		}
		if persistedMsg.CopilotDraftID == nil || *persistedMsg.CopilotDraftID != orphanSent.ID {
			t.Fatalf("expected persisted outbound message bound to draft %d, got %+v", orphanSent.ID, persistedMsg.CopilotDraftID)
		}
		if err := db.Exec(`DROP TRIGGER fail_restart_draft_writeback;`).Error; err != nil {
			t.Fatalf("drop trigger: %v", err)
		}
		var beforeRestart model.AIPendingDraft
		db.First(&beforeRestart, orphanSent.ID)
		if beforeRestart.Status != model.DraftStatusSending || beforeRestart.SentMessageID != nil {
			t.Fatalf("expected draft left in sending with nil sent_message_id before restart, got %+v", beforeRestart)
		}

		// Case B: Crash BEFORE outbound message persisted (no DB evidence)
		orphanUnknown := model.AIPendingDraft{
			SessionKey:       DefaultWorkbenchSessionKey(user.ID) + ":other",
			UserID:           user.ID,
			ContactID:        ct.ID,
			ContactName:      ct.DisplayName,
			ChannelID:        ch.ID,
			ChannelName:      ch.Name,
			TargetLang:       "English",
			ChineseDraft:     "无证据草稿",
			FinalText:        "Never persisted outbound text.",
			Status:           model.DraftStatusSending,
			SendingStartedAt: &t0,
			ExpiresAt:        time.Now().Add(30 * time.Minute),
		}
		db.Create(&orphanUnknown)

		// Simulate process restart via fresh NewService
		pipe2 := inbox.NewPipeline(db, ws.NewHub())
		pipe2.SetTextTransport(tr)
		t.Cleanup(pipe2.Close)
		restartedSvc := NewService(db, pipe2, ws.NewHub(), nil)

		var gotSent, gotUnknown model.AIPendingDraft
		db.First(&gotSent, orphanSent.ID)
		db.First(&gotUnknown, orphanUnknown.ID)

		if gotSent.Status != model.DraftStatusSent || gotSent.SentMessageID == nil || *gotSent.SentMessageID != persistedMsg.ID {
			t.Fatalf("expected orphanSent recovered to 'sent' with sent_message_id=%d, got %+v", persistedMsg.ID, gotSent)
		}
		if gotUnknown.Status != model.DraftStatusDeliveryUnknown || gotUnknown.DeliveryError == "" {
			t.Fatalf("expected orphanUnknown recovered to 'delivery_unknown', got %+v", gotUnknown)
		}

		// Neither orphan may be re-sent on confirm, and BOTH sessions must be clearable
		if _, _, _, err := restartedSvc.ConfirmDraft(context.Background(), user, orphanSent.ID); !errors.Is(err, ErrDraftConflict) {
			t.Fatalf("expected ErrDraftConflict on orphanSent confirm, got %v", err)
		}
		if _, _, _, err := restartedSvc.ConfirmDraft(context.Background(), user, orphanUnknown.ID); !errors.Is(err, ErrDraftConflict) {
			t.Fatalf("expected ErrDraftConflict on orphanUnknown confirm, got %v", err)
		}
		if tr.count() != 1 {
			t.Fatalf("expected exactly 1 transport send total (from original ConfirmDraft, 0 on restart/retries), got %d", tr.count())
		}
		if err := restartedSvc.ClearSession(user, orphanSent.SessionKey); err != nil {
			t.Fatalf("expected ClearSession on orphanSent session to succeed, got %v", err)
		}
		if err := restartedSvc.ClearSession(user, orphanUnknown.SessionKey); err != nil {
			t.Fatalf("expected ClearSession on orphanUnknown session to succeed, got %v", err)
		}
	})

	t.Run("identical_text_other_draft_and_send_immediately_never_prove_orphan_sent", func(t *testing.T) {
		tr := newBlockingFakeTransport(false, nil)
		db, svc, user, ct, ch := setupCopilotTestEnv(t, tr)
		t0 := time.Now().Add(-3 * time.Second)
		const sharedText = "OK"

		// Orphan draft A interrupted before sending
		draftA := model.AIPendingDraft{
			SessionKey:       DefaultWorkbenchSessionKey(user.ID) + ":a",
			UserID:           user.ID,
			ContactID:        ct.ID,
			ContactName:      ct.DisplayName,
			ChannelID:        ch.ID,
			ChannelName:      ch.Name,
			TargetLang:       model.OutboundLangRaw,
			ChineseDraft:     sharedText,
			FinalText:        sharedText,
			Status:           model.DraftStatusSending,
			SendingStartedAt: &t0,
			ExpiresAt:        time.Now().Add(30 * time.Minute),
		}
		if err := db.Create(&draftA).Error; err != nil {
			t.Fatalf("create draftA: %v", err)
		}

		// Negative 1: Another draft B with identical FinalText confirms and sends
		draftB := model.AIPendingDraft{
			SessionKey:   DefaultWorkbenchSessionKey(user.ID) + ":b",
			UserID:       user.ID,
			ContactID:    ct.ID,
			ContactName:  ct.DisplayName,
			ChannelID:    ch.ID,
			ChannelName:  ch.Name,
			TargetLang:   model.OutboundLangRaw,
			ChineseDraft: sharedText,
			FinalText:    sharedText,
			Status:       model.DraftStatusPending,
			ExpiresAt:    time.Now().Add(30 * time.Minute),
		}
		if err := db.Create(&draftB).Error; err != nil {
			t.Fatalf("create draftB: %v", err)
		}
		if _, sentB, _, err := svc.ConfirmDraft(context.Background(), user, draftB.ID); err != nil || sentB == nil {
			t.Fatalf("ConfirmDraft(draftB) failed: err=%v msg=%v", err, sentB)
		}

		// Negative 2: Direct SendImmediately sends identical text on same contact/channel/user (no draft claim)
		rt := &toolRuntime{
			svc:          svc,
			user:         user,
			sessionKey:   DefaultWorkbenchSessionKey(user.ID) + ":direct",
			entryChannel: model.AIEntryWorkbench,
		}
		directArgs, _ := json.Marshal(map[string]any{
			"contact_id":       ct.ID,
			"channel_id":       ch.ID,
			"chinese_message":  sharedText,
			"target_lang":      model.OutboundLangRaw,
			"send_immediately": true,
		})
		directOut, err := rt.handlePrepareOrSendReply(context.Background(), directArgs)
		if err != nil {
			t.Fatalf("SendImmediately failed: %v", err)
		}
		var directRes map[string]any
		if err := json.Unmarshal([]byte(directOut), &directRes); err != nil || directRes["status"] != "sent" {
			t.Fatalf("expected direct SendImmediately status=sent, got %s (err=%v)", directOut, err)
		}

		// Opening session A (ListMessages) & explicit ReconcileDraft on A must NEVER infer sent!
		if _, _, err := svc.ListMessages(user, draftA.SessionKey, 20); err != nil {
			t.Fatalf("ListMessages(draftA session) failed: %v", err)
		}
		var afterList model.AIPendingDraft
		db.First(&afterList, draftA.ID)
		if afterList.Status != model.DraftStatusDeliveryUnknown || afterList.SentMessageID != nil {
			t.Fatalf("draftA falsely matched identical text after ListMessages! got %+v", afterList)
		}
		recA, changed, recErr := svc.ReconcileDraft(user, draftA.ID)
		if recErr != nil || changed || recA.Status != model.DraftStatusDeliveryUnknown || recA.SentMessageID != nil {
			t.Fatalf("expected ReconcileDraft(draftA) to stay delivery_unknown with nil sent_message_id, got rec=%+v changed=%v err=%v", recA, changed, recErr)
		}
		if tr.count() != 2 {
			t.Fatalf("expected only 2 transport sends (draftB + SendImmediately), got %d", tr.count())
		}
	})

	t.Run("legacy_sent_message_id_compatible_and_unassociated_legacy_remains_unknown", func(t *testing.T) {
		tr := newBlockingFakeTransport(false, nil)
		db, svc, user, ct, ch := setupCopilotTestEnv(t, tr)
		t0 := time.Now().Add(-5 * time.Second)

		// Legacy message created before copilot_draft_id existed (CopilotDraftID == nil)
		legacyBoundMsg := model.Message{
			ContactID:    ct.ID,
			ChannelID:    ch.ID,
			Direction:    "out",
			Source:       "ai",
			SenderUserID: &user.ID,
			MsgType:      "text",
			Content:      "Legacy bound message",
			AckStatus:    "sent",
			SentAt:       t0,
		}
		db.Create(&legacyBoundMsg)

		legacyWithID := model.AIPendingDraft{
			SessionKey:    DefaultWorkbenchSessionKey(user.ID) + ":leg1",
			UserID:        user.ID,
			ContactID:     ct.ID,
			ContactName:   ct.DisplayName,
			ChannelID:     ch.ID,
			ChannelName:   ch.Name,
			TargetLang:    model.OutboundLangRaw,
			ChineseDraft:  "Legacy bound message",
			FinalText:     "Legacy bound message",
			Status:        model.DraftStatusDeliveryUnknown,
			SentMessageID: &legacyBoundMsg.ID,
			ExpiresAt:     time.Now().Add(30 * time.Minute),
		}
		db.Create(&legacyWithID)

		rec1, changed1, err1 := svc.ReconcileDraft(user, legacyWithID.ID)
		if err1 != nil || !changed1 || rec1.Status != model.DraftStatusSent || rec1.SentMessageID == nil || *rec1.SentMessageID != legacyBoundMsg.ID {
			t.Fatalf("expected legacy draft with SentMessageID to reconcile to sent, rec=%+v changed=%v err=%v", rec1, changed1, err1)
		}

		// Legacy unassociated message matching content/time WITHOUT SentMessageID or copilot_draft_id
		legacyUnlinkedMsg := model.Message{
			ContactID:    ct.ID,
			ChannelID:    ch.ID,
			Direction:    "out",
			Source:       "ai",
			SenderUserID: &user.ID,
			MsgType:      "text",
			Content:      "Legacy unlinked message",
			AckStatus:    "sent",
			SentAt:       t0,
		}
		db.Create(&legacyUnlinkedMsg)

		legacyNoID := model.AIPendingDraft{
			SessionKey:       DefaultWorkbenchSessionKey(user.ID) + ":leg2",
			UserID:           user.ID,
			ContactID:        ct.ID,
			ContactName:      ct.DisplayName,
			ChannelID:        ch.ID,
			ChannelName:      ch.Name,
			TargetLang:       model.OutboundLangRaw,
			ChineseDraft:     "Legacy unlinked message",
			FinalText:        "Legacy unlinked message",
			Status:           model.DraftStatusSending,
			SendingStartedAt: &t0,
			ExpiresAt:        time.Now().Add(30 * time.Minute),
		}
		db.Create(&legacyNoID)

		rec2, changed2, err2 := svc.ReconcileDraft(user, legacyNoID.ID)
		if err2 != nil || !changed2 || rec2.Status != model.DraftStatusDeliveryUnknown || rec2.SentMessageID != nil {
			t.Fatalf("expected legacy draft without exact link to become delivery_unknown, rec=%+v changed=%v err=%v", rec2, changed2, err2)
		}
		if tr.count() != 0 {
			t.Fatalf("reconciliation must never invoke transport, count=%d", tr.count())
		}
	})

	t.Run("blocked_or_failed_records_never_prove_sent", func(t *testing.T) {
		tr := newBlockingFakeTransport(false, nil)
		db, svc, user, ct, ch := setupCopilotTestEnv(t, tr)

		for _, badAck := range []string{"blocked", "failed"} {
			draftBound := seedPendingDraft(t, db, user, ct, ch)
			db.Model(&draftBound).Update("status", model.DraftStatusSending)
			badMsg := model.Message{
				ContactID:      ct.ID,
				ChannelID:      ch.ID,
				Direction:      "out",
				Source:         "ai",
				SenderUserID:   &user.ID,
				CopilotDraftID: &draftBound.ID,
				MsgType:        "text",
				Content:        draftBound.FinalText,
				AckStatus:      badAck,
				SentAt:         time.Now(),
			}
			if err := db.Create(&badMsg).Error; err != nil {
				t.Fatalf("create %s msg: %v", badAck, err)
			}

			rec, _, err := svc.ReconcileDraft(user, draftBound.ID)
			if err != nil || rec.Status != model.DraftStatusDeliveryUnknown || rec.SentMessageID != nil {
				t.Fatalf("expected %s message bound by copilot_draft_id NOT to prove sent, got rec=%+v err=%v", badAck, rec, err)
			}

			draftLegacyPtr := seedPendingDraft(t, db, user, ct, ch)
			badLegacyMsg := model.Message{
				ContactID:    ct.ID,
				ChannelID:    ch.ID,
				Direction:    "out",
				Source:       "ai",
				SenderUserID: &user.ID,
				MsgType:      "text",
				Content:      draftLegacyPtr.FinalText,
				AckStatus:    badAck,
				SentAt:       time.Now(),
			}
			db.Create(&badLegacyMsg)
			db.Model(&draftLegacyPtr).Updates(map[string]any{
				"status":          model.DraftStatusDeliveryUnknown,
				"sent_message_id": badLegacyMsg.ID,
			})

			recPtr, changedPtr, errPtr := svc.ReconcileDraft(user, draftLegacyPtr.ID)
			if errPtr != nil || changedPtr || recPtr.Status != model.DraftStatusDeliveryUnknown {
				t.Fatalf("expected %s message via SentMessageID NOT to prove sent, got rec=%+v changed=%v err=%v", badAck, recPtr, changedPtr, errPtr)
			}
		}
		if tr.count() != 0 {
			t.Fatalf("reconcile must never invoke transport, got %d", tr.count())
		}
	})

	t.Run("at_most_one_sent_record_per_draft_enforced_by_db_and_pipeline", func(t *testing.T) {
		tr := newBlockingFakeTransport(false, nil)
		db, svc, user, ct, ch := setupCopilotTestEnv(t, tr)
		draft := seedPendingDraft(t, db, user, ct, ch)

		sentDraft, sentMsg, _, err := svc.ConfirmDraft(context.Background(), user, draft.ID)
		if err != nil || sentDraft == nil || sentMsg == nil {
			t.Fatalf("ConfirmDraft failed: err=%v", err)
		}
		if sentMsg.CopilotDraftID == nil || *sentMsg.CopilotDraftID != draft.ID {
			t.Fatalf("expected CopilotDraftID=%d, got %+v", draft.ID, sentMsg.CopilotDraftID)
		}

		// DB unique index must reject a second message bound to the same draft
		dupMsg := model.Message{
			ConversationID: sentMsg.ConversationID,
			ContactID:      ct.ID,
			ChannelID:      ch.ID,
			Direction:      "out",
			Source:         "ai",
			SenderUserID:   &user.ID,
			CopilotDraftID: &draft.ID,
			MsgType:        "text",
			Content:        draft.FinalText,
			AckStatus:      "sent",
			SentAt:         time.Now(),
		}
		if dupErr := db.Create(&dupMsg).Error; dupErr == nil {
			t.Fatalf("expected DB unique index error when inserting second message for same copilot_draft_id")
		}

		// Pipeline defense-in-depth must refuse sending again for the same CopilotDraftID before touching transport
		pipe := inbox.NewPipeline(db, ws.NewHub())
		pipe.SetTextTransport(tr)
		defer pipe.Close()
		draftIDCopy := draft.ID
		_, _, pipeErr := pipe.SendOutboundText(context.Background(), inbox.SendTextRequest{
			ContactID:      ct.ID,
			ChannelID:      ch.ID,
			ActorUser:      user,
			Source:         "ai",
			Content:        draft.FinalText,
			TargetLang:     draft.TargetLang,
			CopilotDraftID: &draftIDCopy,
		})
		var outErr *inbox.OutboundError
		if !errors.As(pipeErr, &outErr) || outErr.Code != "DRAFT_ALREADY_SENT" || outErr.TransportAttempted {
			t.Fatalf("expected DRAFT_ALREADY_SENT conflict without touching transport, got %v", pipeErr)
		}
		if tr.count() != 1 {
			t.Fatalf("expected exactly 1 transport send total, got %d", tr.count())
		}
	})

	t.Run("pre_transport_definite_error_allows_safe_retry", func(t *testing.T) {
		tr := newBlockingFakeTransport(false, nil)
		db, svc, user, ct, _ := setupCopilotTestEnv(t, tr)

		// WABA channel with NO inbound message fails deterministically BEFORE touching transport
		wabaCh := model.WAChannel{
			Name:         "WABA-Main",
			ChannelType:  model.ChannelTypeWABAAPI,
			ShareMode:    model.ShareModeMain,
			Phone:        "+18005559999",
			Status:       model.ChannelStatusOnline,
			CircuitState: model.CircuitClosed,
		}
		db.Create(&wabaCh)
		draft := seedPendingDraft(t, db, user, ct, &wabaCh)

		if _, _, _, err := svc.ConfirmDraft(context.Background(), user, draft.ID); err == nil {
			t.Fatalf("expected WABA 24h pre-transport failure")
		}
		if tr.count() != 0 {
			t.Fatalf("pre-transport failure must not invoke transport, count=%d", tr.count())
		}

		var afterPreErr model.AIPendingDraft
		db.First(&afterPreErr, draft.ID)
		if afterPreErr.Status != model.DraftStatusPending {
			t.Fatalf("expected definite pre-transport failure to restore status='pending', got %q", afterPreErr.Status)
		}

		// Open 24h WABA window via inbound message -> retry ConfirmDraft succeeds!
		db.Create(&model.Message{
			ContactID: ct.ID,
			ChannelID: wabaCh.ID,
			Direction: "in",
			Source:    "customer",
			MsgType:   "text",
			Content:   "Hello from buyer",
			AckStatus: "read",
			SentAt:    time.Now(),
		})

		sentDraft, sentMsg, _, err := svc.ConfirmDraft(context.Background(), user, draft.ID)
		if err != nil || sentMsg == nil || sentDraft == nil || sentDraft.Status != model.DraftStatusSent {
			t.Fatalf("expected retry ConfirmDraft to succeed once pre-transport blocker resolved, err=%v draft=%+v", err, sentDraft)
		}
		if tr.count() != 1 {
			t.Fatalf("expected exactly 1 transport send after safe retry, got %d", tr.count())
		}
	})

	t.Run("atomic_confirm_vs_clear_session_race", func(t *testing.T) {
		tr := newBlockingFakeTransport(true, nil)
		db, svc, user, ct, ch := setupCopilotTestEnv(t, tr)
		draft := seedPendingDraft(t, db, user, ct, ch)
		db.Create(&model.AICopilotMessage{
			SessionKey: draft.SessionKey,
			UserID:     user.ID,
			Role:       "assistant",
			Content:    "Race test draft",
			DraftID:    &draft.ID,
			CreatedAt:  time.Now(),
		})

		confirmDone := make(chan error, 1)
		go func() {
			_, _, _, err := svc.ConfirmDraft(context.Background(), user, draft.ID)
			confirmDone <- err
		}()
		<-tr.enteredCh

		// ClearSession during active in-flight transport MUST fail atomically without deleting turns
		if err := svc.ClearSession(user, draft.SessionKey); !errors.Is(err, ErrDraftConflict) {
			t.Fatalf("expected ClearSession ErrDraftConflict while transport in flight, got %v", err)
		}
		var midCnt int64
		db.Model(&model.AICopilotMessage{}).Where("session_key = ? AND user_id = ?", draft.SessionKey, user.ID).Count(&midCnt)
		if midCnt != 1 {
			t.Fatalf("session messages must NOT be deleted while send in flight, count=%d", midCnt)
		}

		close(tr.releaseCh)
		if err := <-confirmDone; err != nil {
			t.Fatalf("expected ConfirmDraft to succeed, got %v", err)
		}

		// After confirm finishes, ClearSession MUST succeed cleanly
		if err := svc.ClearSession(user, draft.SessionKey); err != nil {
			t.Fatalf("expected ClearSession to succeed after ConfirmDraft completed, got %v", err)
		}
		var endCnt int64
		db.Model(&model.AICopilotMessage{}).Where("session_key = ? AND user_id = ?", draft.SessionKey, user.ID).Count(&endCnt)
		if endCnt != 0 {
			t.Fatalf("expected 0 messages after ClearSession, got %d", endCnt)
		}
	})
}
