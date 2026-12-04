import './miniDom';
import assert from 'node:assert/strict';
import React, { act } from 'react';
import { createRoot, Root } from 'react-dom/client';
import { InboxThreeColumn } from '../src/components/InboxThreeColumn';
import { CopilotDrawer } from '../src/components/CopilotDrawer';
import { emitWSEvent, useAppStore } from '../src/stores/appStore';
import {
  DEFAULT_LANG_DICTIONARY,
  DEFAULT_STAGE_DICTIONARY,
  DEFAULT_TAG_DICTIONARY,
} from '../src/lib/dictionary';
import {
  findByText,
  findElements,
  MiniElement,
  MiniEvent,
  MiniHTMLInputElement,
  MiniHTMLTextAreaElement,
  setInputValue,
} from './miniDom';

interface Deferred<T = any> {
  promise: Promise<T>;
  resolve: (val: T) => void;
  reject: (err: any) => void;
}

function createDeferred<T = any>(): Deferred<T> {
  let resolve!: (val: T) => void;
  let reject!: (err: any) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

function makeJsonResponse(body: any, status = 200): Response {
  return {
    ok: status >= 200 && status < 300,
    status,
    headers: new Headers({ 'Content-Type': 'application/json' }),
    json: async () => body,
    text: async () => JSON.stringify(body),
  } as unknown as Response;
}

interface RecordedRequest {
  url: string;
  method: string;
  bodyText: string;
  body: any;
  init: RequestInit;
}

const CONTACT_A = {
  id: 1,
  display_name: 'Alice Client',
  primary_phone: '+1-111-1111',
  country_code: 'US',
  owner_user_id: 10,
  owner_name: 'Sales 10',
  stage: 'following',
  qual_status: 'valid',
  ai_takeover: false,
  preferred_lang: 'en',
  tags: [],
  notes: '',
  is_pinned: false,
  is_group: false,
  unread_count: 0,
  last_msg_preview: 'Hi Alice',
  last_msg_direction: 'in',
  last_msg_at: '10:00',
  unreplied_minutes: 0,
};

const CONTACT_B = {
  id: 2,
  display_name: 'Bob Client',
  primary_phone: '+49-2222-2222',
  country_code: 'DE',
  owner_user_id: 10,
  owner_name: 'Sales 10',
  stage: 'following',
  qual_status: 'valid',
  ai_takeover: false,
  preferred_lang: 'de',
  tags: [],
  notes: '',
  is_pinned: false,
  is_group: false,
  unread_count: 0,
  last_msg_preview: 'Hi Bob',
  last_msg_direction: 'in',
  last_msg_at: '10:05',
  unreplied_minutes: 0,
};

const CHANNEL_QR = {
  id: 11,
  name: 'QR Main 11',
  phone: '+86138000011',
  channel_type: 'personal_qr',
  share_mode: 'shared_main',
  status: 'connected',
};

function makeTimelinePayload(
  contact: any,
  opts: {
    hasHistory?: boolean;
    inferredLang?: string;
    messages?: any[];
    followUps?: any[];
  } = {}
) {
  return {
    contact: { ...contact },
    has_shared_main: true,
    has_private_channel: false,
    has_waba_api: false,
    identities: [],
    messages: opts.messages ?? [
      {
        id: contact.id * 100 + 1,
        contact_id: contact.id,
        channel_id: CHANNEL_QR.id,
        direction: 'in',
        msg_type: 'text',
        content: contact.id === 1 ? 'ALICE_HISTORY_MSG' : 'BOB_HISTORY_MSG',
        sent_at: '2026-04-01T10:00:00Z',
        ack_status: 'read',
      },
    ],
    sendable_channels: [CHANNEL_QR],
    default_channel_id: CHANNEL_QR.id,
    channel_windows: [
      {
        channel_id: CHANNEL_QR.id,
        channel_type: 'personal_qr',
        has_history: opts.hasHistory ?? true,
        can_reach: true,
        within_window: true,
      },
    ],
    history_sync: { supported: false, has_anchor: false },
    follow_ups: opts.followUps ?? [],
    inferred_lang: opts.inferredLang ?? contact.preferred_lang ?? 'en',
  };
}

function seedStore(overrides: Record<string, any> = {}) {
  localStorage.clear();
  localStorage.setItem('sealo_token', 'test-token');
  useAppStore.setState({
    loading: false,
    initialized: true,
    enableSandboxSim: false,
    user: {
      id: 10,
      username: 'sales10',
      display_name: 'Sales 10',
      role: 'agent',
      is_active: true,
    } as any,
    ownerTreeCollapsed: false,
    profileDrawerOpen: false,
    activeTab: 'inbox',
    inboxSyncTick: 0,
    stageDict: DEFAULT_STAGE_DICTIONARY,
    tagDict: DEFAULT_TAG_DICTIONARY,
    langDict: DEFAULT_LANG_DICTIONARY,
    inboxFocusContactId: null,
    activeInboxContactId: null,
    activeInboxContext: null,
    composerFillRequest: null,
    whisperReadMap: {},
    copilotOpen: false,
    ...overrides,
  });
}

async function flushReact(ticks = 4) {
  for (let i = 0; i < ticks; i++) {
    await act(async () => {
      await Promise.resolve();
      await new Promise((r) => setTimeout(r, 0));
    });
  }
}

async function mountComponent(el: React.ReactElement): Promise<{
  container: MiniElement;
  unmount: () => Promise<void>;
}> {
  const container = document.createElement('div') as unknown as MiniElement;
  (document.body as unknown as MiniElement).appendChild(container as any);
  const root: Root = createRoot(container as unknown as Element);
  await act(async () => {
    root.render(el);
  });
  await flushReact(6);
  return {
    container,
    unmount: async () => {
      await act(async () => {
        root.unmount();
      });
      if ((container as any).parentNode) {
        (container as any).parentNode.removeChild(container as any);
      }
    },
  };
}

function findContactCard(container: MiniElement, displayName: string): MiniElement {
  const cards = findElements(
    container,
    (el) =>
      el.tagName === 'DIV' &&
      el.className.includes('p-2.5 rounded-xl cursor-pointer') &&
      el.textContent.includes(displayName)
  );
  assert.ok(cards.length >= 1, `Expected contact card for ${displayName}`);
  return cards[0];
}

function findComposerForm(container: MiniElement): MiniElement {
  const forms = findElements(container, (el) => el.tagName === 'FORM');
  assert.ok(forms.length >= 1, 'Expected composer <form>');
  return forms[forms.length - 1];
}

function findPrimaryTextarea(container: MiniElement): MiniHTMLTextAreaElement {
  const form = findComposerForm(container);
  const textareas = findElements(
    form,
    (el) => el.tagName === 'TEXTAREA' && el.getAttribute('rows') === '3'
  );
  assert.equal(textareas.length, 1, 'Expected 1 main composer textarea');
  return textareas[0] as MiniHTMLTextAreaElement;
}

function findSubmitButton(container: MiniElement): MiniElement {
  const form = findComposerForm(container);
  const btns = findElements(
    form,
    (el) => el.tagName === 'BUTTON' && el.getAttribute('type') === 'submit'
  );
  assert.equal(btns.length, 1, 'Expected 1 composer submit button');
  return btns[0];
}

function findButton(root: MiniElement, label: string): MiniElement {
  const btns = findByText(root, label, 'BUTTON');
  assert.ok(btns.length >= 1, `Expected button containing "${label}"`);
  return btns[0];
}

function installFetchMock(
  handler: (req: RecordedRequest) => Promise<Response> | Response
): RecordedRequest[] {
  const requests: RecordedRequest[] = [];
  (globalThis as any).fetch = async (url: any, init: RequestInit = {}) => {
    const bodyText = typeof init.body === 'string' ? init.body : '';
    let body: any = null;
    if (bodyText) {
      try {
        body = JSON.parse(bodyText);
      } catch {
        body = bodyText;
      }
    }
    const rec: RecordedRequest = {
      url: String(url),
      method: (init.method || 'GET').toUpperCase(),
      bodyText,
      body,
      init,
    };
    requests.push(rec);
    return await handler(rec);
  };
  return requests;
}

function defaultStaticRoutes(url: string, settingsMode: 'preview' | 'direct' = 'direct') {
  if (url.startsWith('/api/v1/contacts') && !url.includes('/contacts/')) {
    return makeJsonResponse({ contacts: [CONTACT_A, CONTACT_B] });
  }
  if (url === '/api/v1/inbox/tree') {
    return makeJsonResponse({
      pool_counts: {
        mine: 2,
        ai_takeover: 0,
        pool_unassigned: 0,
        all: 2,
        pool_key: 0,
        pool_valid: 2,
        pool_nurture: 0,
        pool_invalid: 0,
      },
      seats: [],
      admins: [],
    });
  }
  if (url === '/api/v1/team/colleagues' || url === '/api/v1/users') {
    return makeJsonResponse({ users: [] });
  }
  if (url === '/api/v1/settings') {
    return makeJsonResponse({ outbound_translate_mode: settingsMode });
  }
  if (url.endsWith('/read')) {
    return makeJsonResponse({ ok: true });
  }
  return null;
}

async function testDraftIsolationAndBlockedSwitch() {
  let bobTimelineDeferred = createDeferred<Response>();
  let bobTimelineCalls = 0;

  const requests = installFetchMock(async (req) => {
    const base = defaultStaticRoutes(req.url, 'direct');
    if (base) return base;
    if (req.url.startsWith('/api/v1/contacts/1/timeline')) {
      return makeJsonResponse(makeTimelinePayload(CONTACT_A, { inferredLang: '__RAW__' }));
    }
    if (req.url.startsWith('/api/v1/contacts/2/timeline')) {
      bobTimelineCalls++;
      return bobTimelineDeferred.promise;
    }
    if (req.url === '/api/v1/contacts/2/messages' && req.method === 'POST') {
      return makeJsonResponse({
        message: {
          id: 902,
          contact_id: 2,
          channel_id: CHANNEL_QR.id,
          direction: 'out',
          msg_type: 'text',
          content: req.body.content,
          sent_at: '2026-04-01T10:10:00Z',
          ack_status: 'sent',
        },
      });
    }
    if (req.url.startsWith('/api/v1/contacts/') && req.url.endsWith('/messages')) {
      throw new Error(`Unexpected outbound send to ${req.url}: ${req.bodyText}`);
    }
    return makeJsonResponse({});
  });

  seedStore({ profileDrawerOpen: true });
  const { container, unmount } = await mountComponent(<InboxThreeColumn />);
  try {
    assert.ok(container.textContent.includes('ALICE_HISTORY_MSG'), 'Alice timeline must load');

    // Type draft on Contact A
    const replyTa = findPrimaryTextarea(container);
    assert.equal(replyTa.disabled, false);
    await act(async () => {
      setInputValue(replyTa, 'Draft for Alice');
    });
    assert.equal(findPrimaryTextarea(container).value, 'Draft for Alice');

    // Click Contact B while Bob's timeline stays pending
    const bobCard = findContactCard(container, 'Bob Client');
    await act(async () => {
      bobCard.click();
    });
    await flushReact(2);
    assert.ok(bobTimelineCalls >= 1, 'Expected Bob timeline fetch to start');

    // Before Bob's timeline returns, composer must be cleared & disabled even though activeContact is still A
    const switchingTa = findPrimaryTextarea(container);
    const switchingSubmit = findSubmitButton(container);
    assert.equal(switchingTa.value, '', 'Old draft must not appear when switching to B');
    assert.equal(switchingTa.disabled, true, 'Composer textarea must be disabled while switching');
    assert.equal(switchingSubmit.disabled, true, 'Submit button must be disabled while switching');

    // Attempt programmatic form submit while switching -> zero outbound requests may fire!
    await act(async () => {
      findComposerForm(container).dispatchEvent(
        new MiniEvent('submit', { bubbles: true, cancelable: true })
      );
    });
    await flushReact(2);
    const earlyMsgs = requests.filter((r) => r.method === 'POST' && r.url.endsWith('/messages'));
    assert.equal(earlyMsgs.length, 0, 'Must not send while switching contacts');

    // Also test whisper draft isolation while Bob loads
    await act(async () => {
      findButton(container, '内部批注').click();
    });
    assert.equal(findPrimaryTextarea(container).disabled, true, 'Whisper textarea disabled while switching');
    await act(async () => {
      findButton(container, '回复客户').click();
    });

    // Now resolve Bob's timeline
    bobTimelineDeferred.resolve(
      makeJsonResponse(makeTimelinePayload(CONTACT_B, { inferredLang: '__RAW__' }))
    );
    await flushReact(6);

    assert.ok(container.textContent.includes('BOB_HISTORY_MSG'), 'Bob timeline must render');
    const bobTa = findPrimaryTextarea(container);
    assert.equal(bobTa.disabled, false);
    assert.equal(bobTa.value, '');

    // Send reply to Bob and confirm exact endpoint
    await act(async () => {
      setInputValue(bobTa, 'Reply strictly to Bob');
    });
    assert.equal(findPrimaryTextarea(container).value, 'Reply strictly to Bob', 'Bob textarea must accept input');
    const bobSubmitBtn = findSubmitButton(container);
    assert.equal(bobSubmitBtn.disabled, false, `Bob submit button disabled=${bobSubmitBtn.disabled}, text=${bobSubmitBtn.textContent}`);
    await act(async () => {
      bobSubmitBtn.click();
    });
    await flushReact(4);

    const msgPosts = requests.filter((r) => r.method === 'POST' && r.url.endsWith('/messages'));
    assert.equal(msgPosts.length, 1, `Expected 1 outbound POST, requests=${JSON.stringify(requests.map(r => r.method + ' ' + r.url))}`);
    assert.equal(msgPosts[0].url, '/api/v1/contacts/2/messages');
    assert.equal(msgPosts[0].body.content, 'Reply strictly to Bob');

    // Type a whisper draft on Bob before switching back
    await act(async () => {
      findButton(container, '内部批注').click();
    });
    await act(async () => {
      setInputValue(findPrimaryTextarea(container), 'Whisper for Bob');
    });
    await act(async () => {
      findButton(container, '回复客户').click();
    });

    // Switch back to Alice -> Alice's reply draft must be preserved!
    await act(async () => {
      findContactCard(container, 'Alice Client').click();
    });
    await flushReact(6);
    assert.equal(findPrimaryTextarea(container).value, 'Draft for Alice');

    // Write whisper draft on Alice, switch to Bob, verify Bob's whisper draft is preserved
    await act(async () => {
      findButton(container, '内部批注').click();
    });
    await act(async () => {
      setInputValue(findPrimaryTextarea(container), 'Whisper for Alice');
    });
    bobTimelineDeferred = createDeferred<Response>();
    await act(async () => {
      findContactCard(container, 'Bob Client').click();
    });
    bobTimelineDeferred.resolve(
      makeJsonResponse(makeTimelinePayload(CONTACT_B, { inferredLang: '__RAW__' }))
    );
    await flushReact(6);
    await act(async () => {
      findButton(container, '内部批注').click();
    });
    assert.equal(findPrimaryTextarea(container).value, 'Whisper for Bob');

    console.log('[PASS] testDraftIsolationAndBlockedSwitch');
  } finally {
    await unmount();
  }
}

async function testStaleTranslationDoesNotOverwriteEditedDraftOrNewContact() {
  const translateQueue: Deferred<Response>[] = [];
  let bobDeferred = createDeferred<Response>();

  const requests = installFetchMock(async (req) => {
    const base = defaultStaticRoutes(req.url, 'preview');
    if (base) return base;
    if (req.url.startsWith('/api/v1/contacts/1/timeline')) {
      return makeJsonResponse(makeTimelinePayload(CONTACT_A, { inferredLang: 'en' }));
    }
    if (req.url.startsWith('/api/v1/contacts/2/timeline')) {
      return bobDeferred.promise;
    }
    if (req.url === '/api/v1/ai/translate') {
      const d = createDeferred<Response>();
      translateQueue.push(d);
      return d.promise;
    }
    return makeJsonResponse({});
  });

  seedStore({ profileDrawerOpen: true });
  const { container, unmount } = await mountComponent(<InboxThreeColumn />);
  try {
    // Subcase A: trigger translate preview on A, edit draft BEFORE translation returns -> late translation must be discarded
    const taA = findPrimaryTextarea(container);
    await act(async () => {
      setInputValue(taA, '你好报价');
    });
    await act(async () => {
      findSubmitButton(container).click();
    });
    await flushReact(2);
    assert.equal(translateQueue.length, 1, 'Expected first /ai/translate request');
    const trReq1 = requests.find((r) => r.url === '/api/v1/ai/translate');
    assert.equal(trReq1?.body.contact_id, 1);

    // Edit draft while tr1 is in flight
    await act(async () => {
      setInputValue(findPrimaryTextarea(container), '你好最新报价已改');
    });
    await flushReact(2);

    // Resolve stale translation
    translateQueue[0].resolve(makeJsonResponse({ translated_text: 'STALE_TRANSLATION_1', target_lang: 'en' }));
    await flushReact(4);

    assert.equal(
      findPrimaryTextarea(container).value,
      '你好最新报价已改',
      'Late translation must never overwrite edited draft'
    );
    assert.ok(
      !container.textContent.includes('STALE_TRANSLATION_1'),
      'Late translation must not populate preview after draft edit'
    );

    // Trigger second translate for edited draft, then switch to Bob BEFORE tr2 resolves
    await act(async () => {
      findSubmitButton(container).click();
    });
    await flushReact(2);
    assert.equal(translateQueue.length, 2);

    await act(async () => {
      findContactCard(container, 'Bob Client').click();
    });
    bobDeferred.resolve(makeJsonResponse(makeTimelinePayload(CONTACT_B, { inferredLang: 'de' })));
    await flushReact(6);

    // Now late translation for Alice resolves while user is on Bob
    translateQueue[1].resolve(makeJsonResponse({ translated_text: 'LEAKED_TRANSLATION_B', target_lang: 'en' }));
    await flushReact(4);

    assert.ok(
      !container.textContent.includes('LEAKED_TRANSLATION_B'),
      'Stale translation from A must never leak into B'
    );

    console.log('[PASS] testStaleTranslationDoesNotOverwriteEditedDraftOrNewContact');
  } finally {
    await unmount();
  }
}

async function testColdDmConfirmClearsOnSwitchAndSendsFrozenSnapshot() {
  let timelineBCalls = 0;
  let timelineACalls = 0;

  const requests = installFetchMock(async (req) => {
    const base = defaultStaticRoutes(req.url, 'direct');
    if (base) return base;
    if (req.url.startsWith('/api/v1/contacts/1/timeline')) {
      timelineACalls++;
      return makeJsonResponse(
        makeTimelinePayload(CONTACT_A, { hasHistory: false, messages: [], inferredLang: '__RAW__' })
      );
    }
    if (req.url.startsWith('/api/v1/contacts/2/timeline')) {
      timelineBCalls++;
      return makeJsonResponse(
        makeTimelinePayload(CONTACT_B, { hasHistory: false, messages: [], inferredLang: '__RAW__' })
      );
    }
    if (req.url === '/api/v1/contacts/1/messages' && req.method === 'POST') {
      return makeJsonResponse({
        message: {
          id: 910,
          contact_id: 1,
          channel_id: CHANNEL_QR.id,
          direction: 'out',
          msg_type: 'text',
          content: req.body.content,
          sent_at: '2026-04-01T10:12:00Z',
          ack_status: 'sent',
        },
      });
    }
    if (req.method === 'POST' && req.url.endsWith('/messages')) {
      throw new Error(`Unexpected send to ${req.url}`);
    }
    return makeJsonResponse({});
  });

  seedStore({ profileDrawerOpen: true });
  const { container, unmount } = await mountComponent(<InboxThreeColumn />);
  try {
    // Subcase A: trigger cold-DM modal on Alice, then switch to Bob -> modal clears and sends nothing
    await act(async () => {
      setInputValue(findPrimaryTextarea(container), 'Cold A 1');
    });
    await act(async () => {
      findSubmitButton(container).click();
    });
    await flushReact(3);
    assert.ok(container.textContent.includes('已知晓风险，继续发送'), 'Cold DM modal must open on A');

    await act(async () => {
      findContactCard(container, 'Bob Client').click();
    });
    await flushReact(4);
    assert.ok(timelineBCalls >= 1);
    assert.ok(
      !container.textContent.includes('已知晓风险，继续发送'),
      'Cold DM modal must close cleanly on contact switch'
    );
    assert.equal(
      requests.filter((r) => r.method === 'POST' && r.url.endsWith('/messages')).length,
      0
    );

    // Subcase B: switch back to Alice, confirm Cold DM modal -> sends snapshot to Alice
    await act(async () => {
      findContactCard(container, 'Alice Client').click();
    });
    await flushReact(4);
    assert.ok(timelineACalls >= 2);
    await act(async () => {
      setInputValue(findPrimaryTextarea(container), 'Cold A 2');
    });
    await act(async () => {
      findSubmitButton(container).click();
    });
    await flushReact(3);
    await act(async () => {
      findButton(container, '已知晓风险，继续发送').click();
    });
    await flushReact(4);

    const posts = requests.filter((r) => r.method === 'POST' && r.url.endsWith('/messages'));
    assert.equal(posts.length, 1);
    assert.equal(posts[0].url, '/api/v1/contacts/1/messages');
    assert.equal(posts[0].body.content, 'Cold A 2');

    console.log('[PASS] testColdDmConfirmClearsOnSwitchAndSendsFrozenSnapshot');
  } finally {
    await unmount();
  }
}

async function testOutboundAndWhisperAndStaleTimelineDoNotDropNewContactTimeline() {
  const outADeferred = createDeferred<Response>();
  const fuADeferred = createDeferred<Response>();
  const staleTimelineADeferred = createDeferred<Response>();
  const timelineBDeferred = createDeferred<Response>();
  let timelineACount = 0;

  installFetchMock(async (req) => {
    const base = defaultStaticRoutes(req.url, 'direct');
    if (base) return base;
    if (req.url.startsWith('/api/v1/contacts/1/timeline')) {
      timelineACount++;
      if (timelineACount === 1) {
        return makeJsonResponse(makeTimelinePayload(CONTACT_A, { inferredLang: '__RAW__' }));
      }
      // Second timeline refresh on Alice stays pending until after switching to Bob!
      return staleTimelineADeferred.promise;
    }
    if (req.url.startsWith('/api/v1/contacts/2/timeline')) {
      return timelineBDeferred.promise;
    }
    if (req.url === '/api/v1/contacts/1/messages' && req.method === 'POST') {
      return outADeferred.promise;
    }
    if (req.url === '/api/v1/contacts/1/followups' && req.method === 'POST') {
      return fuADeferred.promise;
    }
    return makeJsonResponse({});
  });

  seedStore({ profileDrawerOpen: true });
  const { container, unmount } = await mountComponent(<InboxThreeColumn />);
  try {
    // 1. Enqueue outbound text on Alice (in-flight)
    await act(async () => {
      setInputValue(findPrimaryTextarea(container), 'INFLIGHT_OUTBOUND_A');
    });
    await act(async () => {
      findSubmitButton(container).click();
    });
    await flushReact(2);

    // 2. Enqueue whisper on Alice (in-flight)
    await act(async () => {
      findButton(container, '内部批注').click();
    });
    await act(async () => {
      setInputValue(findPrimaryTextarea(container), 'INFLIGHT_WHISPER_A');
    });
    await act(async () => {
      findSubmitButton(container).click();
    });
    await flushReact(2);

    // 3. Trigger an in-flight timeline refresh for Alice via inboxSyncTick before switching
    await act(async () => {
      useAppStore.setState((s) => ({ inboxSyncTick: s.inboxSyncTick + 1 }));
    });
    await flushReact(2);
    assert.equal(timelineACount, 2, 'Expected in-flight refresh timeline request for A');

    // 4. Switch to Bob while all three Alice async requests are pending
    await act(async () => {
      findContactCard(container, 'Bob Client').click();
    });
    await flushReact(2);

    // 5. While Bob's timeline is STILL pending, complete A's outbound, A's whisper, and A's stale timeline!
    outADeferred.resolve(
      makeJsonResponse({
        message: {
          id: 951,
          contact_id: 1,
          channel_id: CHANNEL_QR.id,
          direction: 'out',
          msg_type: 'text',
          content: 'INFLIGHT_OUTBOUND_A',
          sent_at: '2026-04-01T10:15:00Z',
          ack_status: 'sent',
        },
      })
    );
    fuADeferred.resolve(
      makeJsonResponse({
        follow_up: {
          id: 952,
          contact_id: 1,
          entry_type: 'whisper',
          content: 'INFLIGHT_WHISPER_A',
          author_name: 'Sales 10',
          created_at: '2026-04-01T10:15:01Z',
        },
      })
    );
    staleTimelineADeferred.resolve(
      makeJsonResponse(
        makeTimelinePayload(CONTACT_A, {
          messages: [
            {
              id: 950,
              contact_id: 1,
              channel_id: CHANNEL_QR.id,
              direction: 'in',
              msg_type: 'text',
              content: 'STALE_ALICE_SHOULD_NOT_SHOW',
              sent_at: '2026-04-01T10:01:00Z',
            },
          ],
        })
      )
    );
    await flushReact(6);

    // 6. Now resolve Bob's timeline -> MUST NOT have been dropped by ++timelineReqSeqRef from A!
    timelineBDeferred.resolve(
      makeJsonResponse(
        makeTimelinePayload(CONTACT_B, {
          inferredLang: '__RAW__',
          messages: [
            {
              id: 960,
              contact_id: 2,
              channel_id: CHANNEL_QR.id,
              direction: 'in',
              msg_type: 'text',
              content: 'BOB_TIMELINE_MSG_UNIQUE',
              sent_at: '2026-04-01T10:16:00Z',
            },
          ],
          followUps: [
            {
              id: 961,
              contact_id: 2,
              entry_type: 'whisper',
              content: 'BOB_FOLLOWUP_UNIQUE',
              author_name: 'Sales 10',
              created_at: '2026-04-01T10:16:05Z',
            },
          ],
        })
      )
    );
    await flushReact(6);

    const rendered = container.textContent;
    assert.ok(
      rendered.includes('BOB_TIMELINE_MSG_UNIQUE'),
      'B timeline messages must render after A outbound/whisper/timeline resolved while B was loading'
    );
    assert.ok(rendered.includes('BOB_FOLLOWUP_UNIQUE'), 'B follow-ups must render');
    assert.ok(
      !rendered.includes('STALE_ALICE_SHOULD_NOT_SHOW'),
      'Stale Alice timeline must not overwrite Bob view'
    );
    assert.ok(
      !rendered.includes('INFLIGHT_WHISPER_A'),
      'Alice completed whisper must not inject into Bob timeline'
    );

    console.log('[PASS] testOutboundAndWhisperAndStaleTimelineDoNotDropNewContactTimeline');
  } finally {
    await unmount();
  }
}

async function testAttachmentSendBindsToActiveContact() {
  let bobTimelineDeferred = createDeferred<Response>();

  const requests = installFetchMock(async (req) => {
    const base = defaultStaticRoutes(req.url, 'direct');
    if (base) return base;
    if (req.url.startsWith('/api/v1/contacts/1/timeline')) {
      return makeJsonResponse(makeTimelinePayload(CONTACT_A, { inferredLang: '__RAW__' }));
    }
    if (req.url.startsWith('/api/v1/contacts/2/timeline')) {
      return bobTimelineDeferred.promise;
    }
    if (req.url === '/api/v1/contacts/1/media' && req.method === 'POST') {
      return makeJsonResponse({
        message: {
          id: 970,
          contact_id: 1,
          channel_id: CHANNEL_QR.id,
          direction: 'out',
          msg_type: 'image',
          content: 'See attached A',
          media_url: '/api/v1/media/quote-a.png',
          sent_at: '2026-04-01T10:20:00Z',
          ack_status: 'sent',
        },
      });
    }
    if (req.url === '/api/v1/contacts/2/media') {
      throw new Error('Must never upload A staged attachment to Contact B');
    }
    return makeJsonResponse({});
  });

  seedStore({ profileDrawerOpen: true });
  const { container, unmount } = await mountComponent(<InboxThreeColumn />);
  try {
    const fileInput = findElements(
      container,
      (el) => el.tagName === 'INPUT' && el.getAttribute('type') === 'file'
    )[0] as MiniHTMLInputElement;
    assert.ok(fileInput, 'Expected hidden file input');

    const mockFile = new File(['pngbytes'], 'quote-a.png', { type: 'image/png' });
    await act(async () => {
      fileInput.files = [mockFile];
      fileInput.dispatchEvent(new MiniEvent('change', { bubbles: true, cancelable: true }));
    });
    await flushReact(2);
    assert.ok(container.textContent.includes('quote-a.png'), 'Staged attachment preview must render on A');

    // Switch to Bob -> staged file clears immediately
    await act(async () => {
      findContactCard(container, 'Bob Client').click();
    });
    bobTimelineDeferred.resolve(makeJsonResponse(makeTimelinePayload(CONTACT_B, { inferredLang: '__RAW__' })));
    await flushReact(6);
    assert.ok(!container.textContent.includes('quote-a.png'), 'Staged attachment must clear on switch to B');

    // Switch back to Alice, stage file + caption, send -> uploads to /contacts/1/media
    await act(async () => {
      findContactCard(container, 'Alice Client').click();
    });
    await flushReact(4);

    const fileInput2 = findElements(
      container,
      (el) => el.tagName === 'INPUT' && el.getAttribute('type') === 'file'
    )[0] as MiniHTMLInputElement;
    await act(async () => {
      fileInput2.files = [mockFile];
      fileInput2.dispatchEvent(new MiniEvent('change', { bubbles: true, cancelable: true }));
      setInputValue(findPrimaryTextarea(container), 'See attached A');
    });
    await flushReact(2);
    await act(async () => {
      findSubmitButton(container).click();
    });
    await flushReact(5);

    const mediaPosts = requests.filter((r) => r.method === 'POST' && r.url.endsWith('/media'));
    assert.equal(mediaPosts.length, 1);
    assert.equal(mediaPosts[0].url, '/api/v1/contacts/1/media');
    assert.ok(mediaPosts[0].init.body instanceof FormData, 'Expected FormData upload');
    assert.equal((mediaPosts[0].init.body as FormData).get('channel_id'), String(CHANNEL_QR.id));

    console.log('[PASS] testAttachmentSendBindsToActiveContact');
  } finally {
    await unmount();
  }
}

async function testCopilotDrawerAtomicConfirmUI() {
  const confirmDeferred = createDeferred<Response>();
  let sessionDraftStatus = 'pending';
  let cleared = false;

  const requests = installFetchMock(async (req) => {
    if (req.url === '/api/v1/copilot/messages' && req.method === 'GET') {
      if (cleared) {
        return makeJsonResponse({ messages: [] });
      }
      return makeJsonResponse({
        messages: [
          {
            id: 1,
            role: 'assistant',
            content: 'Prepared draft for Alice.',
            created_at: '2026-04-01T10:00:00Z',
            draft: {
              id: 77,
              contact_id: 1,
              contact_name: 'Alice Client',
              channel_id: 11,
              channel_name: 'QR Main 11',
              chinese_draft: '你好，这是报价单',
              final_text: 'Hello, here is the quote.',
              target_lang: 'en',
              status: sessionDraftStatus,
            },
          },
        ],
      });
    }
    if (req.url === '/api/v1/copilot/drafts/77/confirm' && req.method === 'POST') {
      sessionDraftStatus = 'delivery_unknown';
      return confirmDeferred.promise;
    }
    if (req.url === '/api/v1/copilot/drafts/77/reconcile' && req.method === 'POST') {
      sessionDraftStatus = 'sent';
      return makeJsonResponse({
        changed: true,
        draft: {
          id: 77,
          status: 'sent',
          sent_message_id: 901,
        },
      });
    }
    if (req.url === '/api/v1/copilot/messages' && req.method === 'DELETE') {
      cleared = true;
      return makeJsonResponse({ cleared: true });
    }
    return makeJsonResponse({});
  });

  seedStore({
    copilotOpen: true,
    activeInboxContactId: 1,
    activeInboxContext: {
      contactId: 1,
      displayName: 'Alice Client',
      primaryPhone: '+1-111-1111',
      countryCode: 'US',
      stage: 'following',
      aiTakeover: false,
      targetLang: 'en',
      isGroup: false,
    },
  });

  const { container, unmount } = await mountComponent(<CopilotDrawer />);
  try {
    const confirmBtn = findButton(container, '确认发送');
    await act(async () => {
      confirmBtn.click();
      confirmBtn.click();
    });
    await flushReact(2);

    const confirmPosts = requests.filter((r) => r.url === '/api/v1/copilot/drafts/77/confirm');
    assert.equal(confirmPosts.length, 1, 'Double-clicking Confirm must send only 1 POST');
    assert.equal(confirmBtn.disabled, true, 'Confirm button must disable while in-flight');

    // Simulate ambiguous post-send DB failure returning HTTP 500 while server locks draft to delivery_unknown
    confirmDeferred.resolve(makeJsonResponse({ error: 'persist failed', sent_message_id: 901 }, 500));
    await flushReact(5);

    assert.ok(container.textContent.includes('状态待核实'), 'Draft status must reload to delivery_unknown');
    assert.equal(
      findByText(container, '确认发送', 'BUTTON').length,
      0,
      'Must not offer Confirm button while draft status is delivery_unknown'
    );

    // Clicking reconcile button verifies evidence and transitions draft to sent
    const reconcileBtn = findButton(container, '核对发送状态');
    await act(async () => {
      reconcileBtn.click();
    });
    await flushReact(5);
    assert.ok(container.textContent.includes('已发出'), 'Draft status must update to sent after reconciliation');

    // Session clear button works cleanly once no longer sending
    const clearBtns = findElements(
      container,
      (el) => el.tagName === 'BUTTON' && el.getAttribute('title') === '清空当前对话上下文'
    );
    assert.equal(clearBtns.length, 1);
    await act(async () => {
      clearBtns[0].click();
    });
    await flushReact(4);
    assert.equal(
      requests.filter((r) => r.url === '/api/v1/copilot/messages' && r.method === 'DELETE').length,
      1,
      'Expected DELETE /api/v1/copilot/messages to run cleanly'
    );

    console.log('[PASS] testCopilotDrawerAtomicConfirmUI');
  } finally {
    await unmount();
  }
}

async function testInflightCacheProtectionVsRevokedMessageAnd50FollowUpLimit() {
  let timelineACall = 0;
  const t1Deferred = createDeferred<Response>();
  const t2Deferred = createDeferred<Response>();

  installFetchMock(async (req) => {
    const base = defaultStaticRoutes(req.url, 'direct');
    if (base) return base;
    if (req.url.startsWith('/api/v1/contacts/1/timeline')) {
      timelineACall++;
      if (timelineACall === 1) {
        return makeJsonResponse(makeTimelinePayload(CONTACT_A, { inferredLang: '__RAW__' }));
      }
      if (timelineACall === 2) {
        return t1Deferred.promise;
      }
      return t2Deferred.promise;
    }
    if (req.url === '/api/v1/contacts/1/messages' && req.method === 'POST') {
      return makeJsonResponse({
        message: {
          id: 501,
          contact_id: 1,
          channel_id: CHANNEL_QR.id,
          direction: 'out',
          msg_type: 'text',
          content: 'MSG_CONFIRM_RACE',
          sent_at: '2026-04-01T10:20:00Z',
          ack_status: 'sent',
        },
      });
    }
    if (req.url === '/api/v1/contacts/1/followups' && req.method === 'POST') {
      return makeJsonResponse({
        follow_up: {
          id: 601,
          contact_id: 1,
          entry_type: 'manual',
          content: 'WHISPER_CONFIRM_RACE',
          author_name: 'Sales 10',
          created_at: '2026-04-01T10:20:05Z',
        },
      });
    }
    return makeJsonResponse({});
  });

  seedStore({ profileDrawerOpen: true });
  const { container, unmount } = await mountComponent(<InboxThreeColumn />);
  try {
    assert.ok(container.textContent.includes('ALICE_HISTORY_MSG'), 'Initial Alice timeline loaded');

    // 1. Start in-flight timeline refresh T1 (started BEFORE M1 & F1 confirm)
    await act(async () => {
      useAppStore.setState((s) => ({ inboxSyncTick: s.inboxSyncTick + 1 }));
    });
    await flushReact(2);
    assert.equal(timelineACall, 2, 'Expected T1 timeline request to start');

    // 2. While T1 is pending, send and confirm outbound message 501 + follow-up 601
    await act(async () => {
      setInputValue(findPrimaryTextarea(container), 'MSG_CONFIRM_RACE');
    });
    await act(async () => {
      findSubmitButton(container).click();
    });
    await flushReact(4);

    await act(async () => {
      findButton(container, '跟进小记').click();
    });
    await act(async () => {
      setInputValue(findPrimaryTextarea(container), 'WHISPER_CONFIRM_RACE');
    });
    await act(async () => {
      findSubmitButton(container).click();
    });
    await flushReact(4);

    // 3. Resolve T1 WITHOUT 501 and 601 -> T1 must NOT wipe newly confirmed 501 / 601
    t1Deferred.resolve(
      makeJsonResponse(makeTimelinePayload(CONTACT_A, { inferredLang: '__RAW__' }))
    );
    await flushReact(6);

    assert.ok(
      container.textContent.includes('MSG_CONFIRM_RACE'),
      'In-flight T1 snapshot must preserve message confirmed after T1 started'
    );
    await act(async () => {
      findButton(container, '跟进动态').click();
    });
    await flushReact(2);
    assert.ok(
      container.textContent.includes('WHISPER_CONFIRM_RACE'),
      'In-flight T1 snapshot must preserve follow-up confirmed after T1 started'
    );

    // 4. Start authoritative T2 AFTER 501 & 601 confirmed; server omits 501 (revoked) and returns 50 newer follow-ups
    await act(async () => {
      useAppStore.setState((s) => ({ inboxSyncTick: s.inboxSyncTick + 1 }));
    });
    await flushReact(2);
    assert.equal(timelineACall, 3, 'Expected authoritative T2 timeline request');

    const authoritative50FollowUps = Array.from({ length: 50 }, (_, idx) => {
      const n = 50 - idx;
      return {
        id: 700 + n,
        contact_id: 1,
        entry_type: 'manual',
        content: `AUTH_FU_${String(n).padStart(2, '0')}`,
        author_name: 'Sales 10',
        created_at: `2026-04-01T11:${String(n).padStart(2, '0')}:00Z`,
      };
    });

    t2Deferred.resolve(
      makeJsonResponse(
        makeTimelinePayload(CONTACT_A, {
          inferredLang: '__RAW__',
          followUps: authoritative50FollowUps,
        })
      )
    );
    await flushReact(6);

    assert.ok(
      !container.textContent.includes('MSG_CONFIRM_RACE'),
      'Authoritative T2 omitting revoked message MUST remove it from DOM'
    );
    assert.ok(
      !container.textContent.includes('WHISPER_CONFIRM_RACE'),
      'Authoritative T2 omitting older follow-up MUST remove it from DOM'
    );
    const allFollowUpBtns = findByText(container, '全部', 'BUTTON');
    const allPill = allFollowUpBtns.find((b) => b.textContent.includes('50'));
    assert.ok(allPill, 'Follow-up count must strictly remain capped at 50 (never 51)');
    assert.ok(!container.textContent.includes('51'), 'Follow-up count must never exceed 50');

    const rightDrawerAsides = findElements(
      container,
      (el) => el.tagName === 'ASIDE' && el.className.includes('w-[308px]')
    );
    assert.equal(rightDrawerAsides.length, 1, 'Expected right follow-up drawer aside');
    const drawerText = rightDrawerAsides[0].textContent;
    const idx50 = drawerText.indexOf('AUTH_FU_50');
    const idx01 = drawerText.indexOf('AUTH_FU_01');
    assert.ok(
      idx50 !== -1 && idx01 !== -1 && idx50 < idx01,
      'Right drawer follow-up server order must be preserved (AUTH_FU_50 before AUTH_FU_01)'
    );

    console.log('[PASS] testInflightCacheProtectionVsRevokedMessageAnd50FollowUpLimit');
  } finally {
    await unmount();
  }
}

async function testOutOfOrderRealtimeDoesNotRegressSummaryOrWabaWindow() {
  const nowMs = Date.now();
  const isoAgo = (ms: number) => new Date(nowMs - ms).toISOString();
  const HOUR = 3600 * 1000;

  const CHANNEL_PRIVATE_QR = {
    id: 11,
    name: 'Private QR 11',
    phone: '+86138000011',
    channel_type: 'personal_qr',
    share_mode: 'bound_private',
    status: 'online',
  };
  const CHANNEL_WABA = {
    id: 22,
    name: 'Official WABA 22',
    phone: '+18005550022',
    channel_type: 'waba_api',
    share_mode: 'shared_main',
    status: 'online',
  };

  const contactA = {
    ...CONTACT_A,
    last_msg_preview: 'NEWEST_OUTBOUND_QUOTE',
    last_msg_direction: 'out',
    last_msg_at: '11:55',
    last_msg_sent_at: isoAgo(5 * 60 * 1000),
    unreplied_minutes: 0,
    last_channel_mode: 'bound_private',
    last_channel_type: 'personal_qr',
    has_private_channel: true,
    has_waba_api: true,
  };
  const contactB = {
    ...CONTACT_B,
    last_msg_preview: 'OLD_EXPIRED_THREAD',
    last_msg_direction: 'in',
    last_msg_at: '昨天',
    last_msg_sent_at: isoAgo(26 * HOUR),
    unreplied_minutes: 1560,
    last_channel_mode: 'shared_main',
    last_channel_type: 'waba_api',
    has_waba_api: true,
  };

  installFetchMock(async (req) => {
    if (req.url.startsWith('/api/v1/contacts') && !req.url.includes('/contacts/')) {
      return makeJsonResponse({ contacts: [contactA, contactB] });
    }
    if (req.url.startsWith('/api/v1/contacts/1/timeline')) {
      return makeJsonResponse({
        contact: contactA,
        has_shared_main: true,
        has_private_channel: true,
        has_waba_api: true,
        identities: [],
        messages: [
          {
            id: 201,
            contact_id: 1,
            channel_id: CHANNEL_WABA.id,
            channel_name: CHANNEL_WABA.name,
            channel_type: 'waba_api',
            share_mode: 'shared_main',
            direction: 'in',
            msg_type: 'text',
            content: 'A_RECENT_WABA_IN',
            sent_at: isoAgo(2 * HOUR),
            ack_status: 'read',
          },
          {
            id: 202,
            contact_id: 1,
            channel_id: CHANNEL_PRIVATE_QR.id,
            channel_name: CHANNEL_PRIVATE_QR.name,
            channel_type: 'personal_qr',
            share_mode: 'bound_private',
            direction: 'out',
            msg_type: 'text',
            content: 'NEWEST_OUTBOUND_QUOTE',
            sent_at: isoAgo(5 * 60 * 1000),
            ack_status: 'sent',
          },
        ],
        sendable_channels: [CHANNEL_PRIVATE_QR, CHANNEL_WABA],
        default_channel_id: CHANNEL_WABA.id,
        channel_windows: [
          {
            channel_id: CHANNEL_PRIVATE_QR.id,
            channel_type: 'personal_qr',
            has_history: true,
            can_reach: true,
            within_window: true,
            window_remaining_sec: 0,
          },
          {
            channel_id: CHANNEL_WABA.id,
            channel_type: 'waba_api',
            requires_24h_window: true,
            window_open: true,
            has_inbound: true,
            has_history: true,
            can_reach: true,
            last_inbound_at: isoAgo(2 * HOUR),
            window_remaining_sec: 22 * 3600,
          },
        ],
        history_sync: { supported: false, has_anchor: false },
        follow_ups: [],
        inferred_lang: '__RAW__',
      });
    }
    if (req.url.startsWith('/api/v1/contacts/2/timeline')) {
      return makeJsonResponse({
        contact: contactB,
        has_shared_main: true,
        has_private_channel: false,
        has_waba_api: true,
        identities: [],
        messages: [
          {
            id: 301,
            contact_id: 2,
            channel_id: CHANNEL_WABA.id,
            channel_name: CHANNEL_WABA.name,
            channel_type: 'waba_api',
            share_mode: 'shared_main',
            direction: 'in',
            msg_type: 'text',
            content: 'B_OLD_INBOUND_26H',
            sent_at: isoAgo(26 * HOUR),
            ack_status: 'read',
          },
        ],
        sendable_channels: [CHANNEL_WABA],
        default_channel_id: CHANNEL_WABA.id,
        channel_windows: [
          {
            channel_id: CHANNEL_WABA.id,
            channel_type: 'waba_api',
            requires_24h_window: true,
            window_open: false,
            has_inbound: true,
            has_history: true,
            can_reach: true,
            last_inbound_at: isoAgo(26 * HOUR),
            window_remaining_sec: 0,
          },
        ],
        history_sync: { supported: false, has_anchor: false },
        follow_ups: [],
        inferred_lang: '__RAW__',
      });
    }
    const base = defaultStaticRoutes(req.url, 'direct');
    if (base) return base;
    return makeJsonResponse({});
  });

  seedStore({ profileDrawerOpen: true });
  const { container, unmount } = await mountComponent(<InboxThreeColumn />);
  try {
    let cardA = findContactCard(container, 'Alice Client');
    assert.ok(cardA.textContent.includes('NEWEST_OUTBOUND_QUOTE'));
    assert.ok(cardA.textContent.includes('✓✓'));
    assert.ok(cardA.textContent.includes('私'));
    assert.ok(
      container.textContent.includes('API 24h 窗口余 22小时'),
      `Expected ~22h WABA window before out-of-order event, got: ${container.textContent}`
    );

    // Emit out-of-order OLDER inbound message on WABA channel (10h ago < 2h ago inbound and < 5m ago outbound)
    await act(async () => {
      emitWSEvent({
        type: 'message.new',
        payload: {
          contact_id: 1,
          channel_id: CHANNEL_WABA.id,
          channel_name: CHANNEL_WABA.name,
          channel_type: 'waba_api',
          share_mode: 'shared_main',
          last_msg_preview: 'OLD_STALE_INBOUND',
          last_msg_at: '01:00',
          last_msg_sent_at: isoAgo(10 * HOUR),
          message: {
            id: 199,
            contact_id: 1,
            channel_id: CHANNEL_WABA.id,
            channel_name: CHANNEL_WABA.name,
            channel_type: 'waba_api',
            share_mode: 'shared_main',
            direction: 'in',
            source: 'customer',
            msg_type: 'text',
            content: 'OLD_STALE_INBOUND',
            sent_at: isoAgo(10 * HOUR),
            ack_status: 'read',
          },
        },
      });
    });
    await flushReact(4);

    cardA = findContactCard(container, 'Alice Client');
    assert.ok(
      cardA.textContent.includes('NEWEST_OUTBOUND_QUOTE'),
      'Out-of-order older message must NOT replace newer outbound preview'
    );
    assert.ok(
      cardA.textContent.includes('✓✓') && !cardA.textContent.includes('[待回]'),
      'Out-of-order older inbound must NOT regress direction from out to in'
    );
    const privateBadges = findElements(
      cardA,
      (el) => el.tagName === 'SPAN' && el.getAttribute('title') === '个人扫码私号进线'
    );
    const wabaBadges = findElements(
      cardA,
      (el) => el.tagName === 'SPAN' && el.getAttribute('title') === '官方 Cloud API 进线'
    );
    assert.ok(
      privateBadges.length === 1 && wabaBadges.length === 0,
      'Out-of-order older WABA message must NOT regress channel badge from bound_private to waba_api'
    );
    assert.ok(
      container.textContent.includes('API 24h 窗口余 22小时'),
      'Out-of-order older inbound must NOT regress WABA 24h window or reset it to 24h'
    );

    // Switch to Contact B whose WABA 24h window is expired (last_inbound_at = 26h ago)
    await act(async () => {
      findContactCard(container, 'Bob Client').click();
    });
    await flushReact(6);
    assert.ok(
      container.textContent.includes('API 24h 免费窗口已超时'),
      'Expected expired WABA window banner on Contact B'
    );
    assert.equal(findPrimaryTextarea(container).disabled, true, 'Composer must be blocked when WABA expired');

    // Emit older (30h ago) and still-expired (25h ago) inbound messages -> must NOT falsely re-open 24h window
    await act(async () => {
      emitWSEvent({
        type: 'message.new',
        payload: {
          contact_id: 2,
          channel_id: CHANNEL_WABA.id,
          channel_type: 'waba_api',
          share_mode: 'shared_main',
          message: {
            id: 299,
            contact_id: 2,
            channel_id: CHANNEL_WABA.id,
            channel_type: 'waba_api',
            share_mode: 'shared_main',
            direction: 'in',
            source: 'customer',
            msg_type: 'text',
            content: 'EXPIRED_30H',
            sent_at: isoAgo(30 * HOUR),
            ack_status: 'read',
          },
        },
      });
      emitWSEvent({
        type: 'message.new',
        payload: {
          contact_id: 2,
          channel_id: CHANNEL_WABA.id,
          channel_type: 'waba_api',
          share_mode: 'shared_main',
          message: {
            id: 300,
            contact_id: 2,
            channel_id: CHANNEL_WABA.id,
            channel_type: 'waba_api',
            share_mode: 'shared_main',
            direction: 'in',
            source: 'customer',
            msg_type: 'text',
            content: 'EXPIRED_25H',
            sent_at: isoAgo(25 * HOUR),
            ack_status: 'read',
          },
        },
      });
    });
    await flushReact(4);
    assert.ok(
      container.textContent.includes('API 24h 免费窗口已超时'),
      'Old/expired inbound messages must NOT re-open expired WABA window'
    );
    assert.equal(findPrimaryTextarea(container).disabled, true);

    // Emit fresh inbound (1h ago) -> window opens with ~23h remaining (computed from sent_at, NOT hardcoded 24h)
    await act(async () => {
      emitWSEvent({
        type: 'message.new',
        payload: {
          contact_id: 2,
          channel_id: CHANNEL_WABA.id,
          channel_type: 'waba_api',
          share_mode: 'shared_main',
          message: {
            id: 305,
            contact_id: 2,
            channel_id: CHANNEL_WABA.id,
            channel_type: 'waba_api',
            share_mode: 'shared_main',
            direction: 'in',
            source: 'customer',
            msg_type: 'text',
            content: 'FRESH_1H',
            sent_at: isoAgo(1 * HOUR),
            ack_status: 'read',
          },
        },
      });
    });
    await flushReact(4);
    assert.ok(
      container.textContent.includes('API 24h 窗口余 22小时') ||
        container.textContent.includes('API 24h 窗口余 23小时'),
      `Expected ~23h WABA window after fresh 1h-old inbound, got: ${container.textContent}`
    );
    assert.equal(findPrimaryTextarea(container).disabled, false);

    console.log('[PASS] testOutOfOrderRealtimeDoesNotRegressSummaryOrWabaWindow');
  } finally {
    await unmount();
  }
}

async function testContactsGetVsNewerWsAndOutOfOrderContactsGets() {
  const baseMs = Date.UTC(2026, 3, 1, 10, 0, 0);
  const isoAt = (secOffset: number) => new Date(baseMs + secOffset * 1000).toISOString();

  const contactA = {
    ...CONTACT_A,
    last_msg_preview: 'A_INITIAL',
    last_msg_direction: 'out',
    last_msg_at: '10:00',
    last_msg_sent_at: isoAt(10),
    last_channel_mode: 'shared_main',
    last_channel_type: 'personal_qr',
    has_shared_main: true,
    unread_count: 0,
  };
  const contactB = {
    ...CONTACT_B,
    last_msg_preview: 'B_INITIAL',
    last_msg_direction: 'out',
    last_msg_at: '10:00',
    last_msg_sent_at: isoAt(5),
    last_channel_mode: 'bound_private',
    last_channel_type: 'personal_qr',
    has_private_channel: true,
    unread_count: 0,
  };

  let contactsMode: 'initial' | 'blocked_stale' | 'auth_removed' | 'ooo_queue' = 'initial';
  let staleGetStartedCount = 0;
  let oooCall = 0;
  const staleGet2Deferred = createDeferred<Response>();
  const get4OlderDeferred = createDeferred<Response>();
  const get5NewerDeferred = createDeferred<Response>();

  installFetchMock(async (req) => {
    if (req.url.startsWith('/api/v1/contacts') && !req.url.includes('/contacts/')) {
      if (contactsMode === 'initial') {
        return makeJsonResponse({ contacts: [contactA, contactB] });
      }
      if (contactsMode === 'blocked_stale') {
        staleGetStartedCount++;
        return staleGet2Deferred.promise;
      }
      if (contactsMode === 'auth_removed') {
        // Authoritative GET started AFTER WS: updates B and removes A
        return makeJsonResponse({
          contacts: [
            {
              ...contactB,
              last_msg_preview: 'B_AUTH_AFTER_WS',
              last_msg_direction: 'out',
              last_msg_at: '10:02',
              last_msg_sent_at: isoAt(120),
              last_channel_mode: 'shared_main',
              last_channel_type: 'waba_api',
              has_waba_api: true,
              unread_count: 0,
            },
          ],
        });
      }
      oooCall++;
      if (oooCall === 1) {
        return get4OlderDeferred.promise;
      }
      return get5NewerDeferred.promise;
    }
    if (req.url.startsWith('/api/v1/contacts/1/timeline')) {
      return makeJsonResponse(makeTimelinePayload(contactA, { inferredLang: '__RAW__' }));
    }
    if (req.url.startsWith('/api/v1/contacts/2/timeline')) {
      return makeJsonResponse(makeTimelinePayload(contactB, { inferredLang: '__RAW__' }));
    }
    const base = defaultStaticRoutes(req.url, 'direct');
    if (base) return base;
    return makeJsonResponse({});
  });

  seedStore({ profileDrawerOpen: false });
  const { container, unmount } = await mountComponent(<InboxThreeColumn />);
  try {
    assert.ok(findContactCard(container, 'Alice Client').textContent.includes('A_INITIAL'));
    assert.ok(findContactCard(container, 'Bob Client').textContent.includes('B_INITIAL'));

    // 1. Start GET #2 (stays blocked) -> emit newer WS message.new for B -> resolve stale GET #2
    contactsMode = 'blocked_stale';
    await act(async () => {
      useAppStore.setState((s) => ({ inboxSyncTick: s.inboxSyncTick + 1 }));
    });
    await flushReact(2);
    assert.equal(staleGetStartedCount, 1, 'Expected blocked contacts GET #2');

    await act(async () => {
      emitWSEvent({
        type: 'message.new',
        payload: {
          contact_id: 2,
          channel_id: 22,
          channel_name: 'Official WABA',
          channel_type: 'waba_api',
          share_mode: 'shared_main',
          last_msg_preview: 'B_WS_NEW_INBOUND',
          last_msg_at: '10:01',
          last_msg_sent_at: isoAt(60),
          message: {
            id: 801,
            contact_id: 2,
            channel_id: 22,
            channel_name: 'Official WABA',
            channel_type: 'waba_api',
            share_mode: 'shared_main',
            direction: 'in',
            source: 'customer',
            msg_type: 'text',
            content: 'B_WS_NEW_INBOUND',
            sent_at: isoAt(60),
            ack_status: 'read',
          },
        },
      });
    });
    await flushReact(4);

    // Resolve stale GET #2 (which still has old preview, out direction, private channel, unread 0, and B below A)
    staleGet2Deferred.resolve(makeJsonResponse({ contacts: [contactA, contactB] }));
    await flushReact(6);

    const cardsAfterStaleGet = findElements(
      container,
      (el) => el.tagName === 'DIV' && el.className.includes('p-2.5 rounded-xl cursor-pointer')
    );
    assert.ok(
      cardsAfterStaleGet[0].textContent.includes('Bob Client'),
      'Stale contacts GET must NOT push newly active WS contact B back below A'
    );
    const cardB = findContactCard(container, 'Bob Client');
    assert.ok(cardB.textContent.includes('B_WS_NEW_INBOUND'), 'WS preview must survive stale GET');
    assert.ok(cardB.textContent.includes('[待回]'), 'WS inbound direction must survive stale GET');
    const wabaBadges = findElements(
      cardB,
      (el) => el.tagName === 'SPAN' && el.getAttribute('title') === '官方 Cloud API 进线'
    );
    assert.equal(wabaBadges.length, 1, 'WS WABA channel badge must survive stale GET');
    assert.ok(
      findElements(cardB, (el) => el.tagName === 'SPAN' && el.className.includes('bg-rose-500') && el.textContent === '1').length === 1,
      'WS unread count=1 must survive stale GET'
    );

    // 2. New authoritative GET #3 started AFTER WS must normally update B and remove A
    contactsMode = 'auth_removed';
    await act(async () => {
      useAppStore.setState((s) => ({ inboxSyncTick: s.inboxSyncTick + 1 }));
    });
    await flushReact(6);
    assert.equal(
      findElements(container, (el) => el.tagName === 'DIV' && el.className.includes('p-2.5 rounded-xl cursor-pointer') && el.textContent.includes('Alice Client')).length,
      0,
      'Authoritative GET removing A must remove Alice from contact list'
    );
    const cardBAuth = findContactCard(container, 'Bob Client');
    assert.ok(cardBAuth.textContent.includes('B_AUTH_AFTER_WS'), 'Authoritative GET must update B preview');
    assert.ok(cardBAuth.textContent.includes('✓✓') && !cardBAuth.textContent.includes('[待回]'), 'Authoritative GET must update B direction');

    // 3. Out-of-order concurrent GETs (#4 older, #5 newer): #5 resolves first, late #4 must NOT regress #5
    contactsMode = 'ooo_queue';
    await act(async () => {
      useAppStore.setState((s) => ({ inboxSyncTick: s.inboxSyncTick + 1 }));
    });
    await flushReact(1);
    await act(async () => {
      useAppStore.setState((s) => ({ inboxSyncTick: s.inboxSyncTick + 1 }));
    });
    await flushReact(1);
    assert.equal(oooCall, 2);

    get5NewerDeferred.resolve(
      makeJsonResponse({
        contacts: [
          {
            ...contactB,
            last_msg_preview: 'B_GET5_NEWEST',
            last_msg_direction: 'in',
            last_msg_sent_at: isoAt(240),
            unread_count: 2,
          },
        ],
      })
    );
    await flushReact(4);
    assert.ok(findContactCard(container, 'Bob Client').textContent.includes('B_GET5_NEWEST'));

    get4OlderDeferred.resolve(
      makeJsonResponse({
        contacts: [
          {
            ...contactB,
            last_msg_preview: 'B_GET4_STALE_REGRESSION',
            last_msg_direction: 'out',
            last_msg_sent_at: isoAt(180),
            unread_count: 0,
          },
        ],
      })
    );
    await flushReact(4);

    const cardBAfterOutOfOrder = findContactCard(container, 'Bob Client');
    assert.ok(
      cardBAfterOutOfOrder.textContent.includes('B_GET5_NEWEST'),
      'Late GET #4 must NOT overwrite newer GET #5'
    );
    assert.ok(
      !cardBAfterOutOfOrder.textContent.includes('B_GET4_STALE_REGRESSION'),
      'Stale GET #4 preview must not appear'
    );
    assert.ok(
      findElements(cardBAfterOutOfOrder, (el) => el.tagName === 'SPAN' && el.className.includes('bg-rose-500') && el.textContent === '2').length === 1,
      'GET #5 unread_count=2 must remain intact after stale GET #4'
    );

    console.log('[PASS] testContactsGetVsNewerWsAndOutOfOrderContactsGets');
  } finally {
    await unmount();
  }
}

async function testFastClientClockOptimisticFailAndSuccessDoNotSwallowNewerInbound() {
  // Server clock is 1 hour BEHIND real browser Date.now() (client clock is 1 hour fast)
  const serverNowMs = Date.now() - 3600 * 1000;
  const serverIso = (secOffset: number) => new Date(serverNowMs + secOffset * 1000).toISOString();

  const contactA = {
    ...CONTACT_A,
    last_msg_preview: 'SERVER_INITIAL_A',
    last_msg_direction: 'in',
    last_msg_at: '09:00',
    last_msg_sent_at: serverIso(0),
    unread_count: 0,
  };

  let postCount = 0;
  let reloadGetDeferred: Deferred<Response> | null = null;

  installFetchMock(async (req) => {
    if (req.url.startsWith('/api/v1/contacts') && !req.url.includes('/contacts/')) {
      if (reloadGetDeferred) {
        const d = reloadGetDeferred;
        reloadGetDeferred = null;
        return d.promise;
      }
      return makeJsonResponse({ contacts: [contactA] });
    }
    if (req.url.startsWith('/api/v1/contacts/1/timeline')) {
      return makeJsonResponse(
        makeTimelinePayload(contactA, {
          inferredLang: '__RAW__',
          messages: [
            {
              id: 101,
              contact_id: 1,
              channel_id: CHANNEL_QR.id,
              direction: 'in',
              msg_type: 'text',
              content: 'SERVER_INITIAL_A',
              sent_at: serverIso(0),
              ack_status: 'read',
            },
          ],
        })
      );
    }
    if (req.url === '/api/v1/contacts/1/messages' && req.method === 'POST') {
      postCount++;
      if (postCount === 1) {
        return makeJsonResponse({ error: 'upstream send timeout' }, 500);
      }
      return makeJsonResponse({
        message: {
          id: 950,
          contact_id: 1,
          channel_id: CHANNEL_QR.id,
          direction: 'out',
          msg_type: 'text',
          content: req.body.content,
          sent_at: serverIso(20),
          ack_status: 'sent',
        },
      });
    }
    const base = defaultStaticRoutes(req.url, 'direct');
    if (base) return base;
    return makeJsonResponse({});
  });

  seedStore({ profileDrawerOpen: false });
  const { container, unmount } = await mountComponent(<InboxThreeColumn />);
  try {
    assert.ok(findContactCard(container, 'Alice Client').textContent.includes('SERVER_INITIAL_A'));

    // Subcase A: Client clock is 1h fast & pre-send FAILS -> preview must roll back AND subsequent server inbound must NOT be swallowed
    const pendingFailReload = createDeferred<Response>();
    reloadGetDeferred = pendingFailReload;
    await act(async () => {
      setInputValue(findPrimaryTextarea(container), 'OPT_WILL_FAIL_FAST_CLOCK');
    });
    await act(async () => {
      findSubmitButton(container).click();
    });
    await flushReact(4);

    // Even BEFORE pendingFailReload resolves, failed optimistic send must have rolled back contact card preview!
    let cardA = findContactCard(container, 'Alice Client');
    assert.ok(
      !cardA.textContent.includes('OPT_WILL_FAIL_FAST_CLOCK'),
      'Failed optimistic send must roll back preview on contact card'
    );
    assert.ok(
      cardA.textContent.includes('SERVER_INITIAL_A'),
      'Contact card must roll back to previous server preview after send failure'
    );
    pendingFailReload.resolve(makeJsonResponse({ contacts: [contactA] }));
    await flushReact(4);

    // Now newer real inbound arrives at serverNow + 10s (still ~1h earlier than client Date.now())
    await act(async () => {
      emitWSEvent({
        type: 'message.new',
        payload: {
          contact_id: 1,
          channel_id: CHANNEL_QR.id,
          channel_name: CHANNEL_QR.name,
          channel_type: 'personal_qr',
          share_mode: 'shared_main',
          last_msg_preview: 'REAL_INBOUND_AFTER_FAIL',
          last_msg_sent_at: serverIso(10),
          message: {
            id: 949,
            contact_id: 1,
            channel_id: CHANNEL_QR.id,
            channel_name: CHANNEL_QR.name,
            channel_type: 'personal_qr',
            share_mode: 'shared_main',
            direction: 'in',
            source: 'customer',
            msg_type: 'text',
            content: 'REAL_INBOUND_AFTER_FAIL',
            sent_at: serverIso(10),
            ack_status: 'read',
          },
        },
      });
    });
    await flushReact(4);
    cardA = findContactCard(container, 'Alice Client');
    assert.ok(
      cardA.textContent.includes('REAL_INBOUND_AFTER_FAIL'),
      'Fast client clock + failed optimistic send must NOT swallow newer real server inbound'
    );

    // Subcase B: Client clock is 1h fast & send SUCCEEDS -> server sent_at (serverNow + 20s) is used, so serverNow + 30s inbound displays!
    await act(async () => {
      setInputValue(findPrimaryTextarea(container), 'OPT_SUCCEED_FAST_CLOCK');
    });
    await act(async () => {
      findSubmitButton(container).click();
    });
    await flushReact(4);
    cardA = findContactCard(container, 'Alice Client');
    assert.ok(cardA.textContent.includes('OPT_SUCCEED_FAST_CLOCK'));

    await act(async () => {
      emitWSEvent({
        type: 'message.new',
        payload: {
          contact_id: 1,
          channel_id: CHANNEL_QR.id,
          channel_name: CHANNEL_QR.name,
          channel_type: 'personal_qr',
          share_mode: 'shared_main',
          last_msg_preview: 'REAL_INBOUND_AFTER_OK',
          last_msg_sent_at: serverIso(30),
          message: {
            id: 951,
            contact_id: 1,
            channel_id: CHANNEL_QR.id,
            channel_name: CHANNEL_QR.name,
            channel_type: 'personal_qr',
            share_mode: 'shared_main',
            direction: 'in',
            source: 'customer',
            msg_type: 'text',
            content: 'REAL_INBOUND_AFTER_OK',
            sent_at: serverIso(30),
            ack_status: 'read',
          },
        },
      });
    });
    await flushReact(4);
    cardA = findContactCard(container, 'Alice Client');
    assert.ok(
      cardA.textContent.includes('REAL_INBOUND_AFTER_OK'),
      'Fast client clock + successful optimistic send must NOT swallow newer real server inbound'
    );

    console.log('[PASS] testFastClientClockOptimisticFailAndSuccessDoNotSwallowNewerInbound');
  } finally {
    await unmount();
  }
}

async function testSlowOutboundConfirmPreservesNewerUnreadAfterSwitchingAway() {
  const baseMs = Date.UTC(2026, 3, 1, 10, 0, 0);
  const isoAt = (secOffset: number) => new Date(baseMs + secOffset * 1000).toISOString();

  const contactA = {
    ...CONTACT_A,
    last_msg_preview: 'A_INIT',
    last_msg_direction: 'in',
    last_msg_sent_at: isoAt(10),
    unread_count: 0,
  };
  const contactB = {
    ...CONTACT_B,
    last_msg_preview: 'B_INIT',
    last_msg_direction: 'in',
    last_msg_sent_at: isoAt(10),
    unread_count: 0,
  };
  const contactC = {
    ...CONTACT_B,
    id: 3,
    display_name: 'Carol Client',
    primary_phone: '+33-3333-3333',
    country_code: 'FR',
    last_msg_preview: 'C_INIT',
    last_msg_direction: 'in',
    last_msg_sent_at: isoAt(10),
    unread_count: 0,
  };

  const alicePostDeferred = createDeferred<Response>();
  const bobPostDeferred = createDeferred<Response>();

  installFetchMock(async (req) => {
    if (req.url.startsWith('/api/v1/contacts') && !req.url.includes('/contacts/')) {
      return makeJsonResponse({ contacts: [contactA, contactB, contactC] });
    }
    if (req.url.startsWith('/api/v1/contacts/1/timeline')) {
      return makeJsonResponse(makeTimelinePayload(contactA, { inferredLang: '__RAW__' }));
    }
    if (req.url.startsWith('/api/v1/contacts/2/timeline')) {
      return makeJsonResponse(makeTimelinePayload(contactB, { inferredLang: '__RAW__' }));
    }
    if (req.url.startsWith('/api/v1/contacts/3/timeline')) {
      return makeJsonResponse(makeTimelinePayload(contactC, { inferredLang: '__RAW__' }));
    }
    if (req.url === '/api/v1/contacts/1/messages' && req.method === 'POST') {
      return alicePostDeferred.promise;
    }
    if (req.url === '/api/v1/contacts/2/messages' && req.method === 'POST') {
      return bobPostDeferred.promise;
    }
    const base = defaultStaticRoutes(req.url, 'direct');
    if (base) return base;
    return makeJsonResponse({});
  });

  seedStore({ profileDrawerOpen: false });
  const { container, unmount } = await mountComponent(<InboxThreeColumn />);
  try {
    // Part 1: Send slow outbound on Alice (A), switch away from A to Carol (C), Bob (B) & Alice (A) both gain new unread, then Alice's slow confirm resolves
    await act(async () => {
      setInputValue(findPrimaryTextarea(container), 'SLOW_OUT_A');
    });
    await act(async () => {
      findSubmitButton(container).click();
    });
    await flushReact(2);

    // Close A by switching to C
    await act(async () => {
      findContactCard(container, 'Carol Client').click();
    });
    await flushReact(4);

    // B receives a new inbound message (unread -> 1) and A also receives a new inbound (even with sent_at slightly earlier than A's slow confirm)
    await act(async () => {
      emitWSEvent({
        type: 'message.new',
        payload: {
          contact_id: 2,
          channel_id: CHANNEL_QR.id,
          channel_name: CHANNEL_QR.name,
          channel_type: 'personal_qr',
          share_mode: 'shared_main',
          last_msg_preview: 'B_UNREAD_NEW',
          last_msg_sent_at: isoAt(30),
          message: {
            id: 980,
            contact_id: 2,
            channel_id: CHANNEL_QR.id,
            channel_name: CHANNEL_QR.name,
            channel_type: 'personal_qr',
            share_mode: 'shared_main',
            direction: 'in',
            source: 'customer',
            msg_type: 'text',
            content: 'B_UNREAD_NEW',
            sent_at: isoAt(30),
            ack_status: 'read',
          },
        },
      });
      emitWSEvent({
        type: 'message.new',
        payload: {
          contact_id: 1,
          channel_id: CHANNEL_QR.id,
          channel_name: CHANNEL_QR.name,
          channel_type: 'personal_qr',
          share_mode: 'shared_main',
          last_msg_preview: 'A_UNREAD_AFTER_SWITCH',
          last_msg_sent_at: isoAt(25),
          message: {
            id: 981,
            contact_id: 1,
            channel_id: CHANNEL_QR.id,
            channel_name: CHANNEL_QR.name,
            channel_type: 'personal_qr',
            share_mode: 'shared_main',
            direction: 'in',
            source: 'customer',
            msg_type: 'text',
            content: 'A_UNREAD_AFTER_SWITCH',
            sent_at: isoAt(25),
            ack_status: 'read',
          },
        },
      });
    });
    await flushReact(4);

    // Resolve slow Alice outbound confirm (with sent_at=isoAt(26) > isoAt(25)!)
    alicePostDeferred.resolve(
      makeJsonResponse({
        message: {
          id: 979,
          contact_id: 1,
          channel_id: CHANNEL_QR.id,
          direction: 'out',
          msg_type: 'text',
          content: 'SLOW_OUT_A',
          sent_at: isoAt(26),
          ack_status: 'sent',
        },
      })
    );
    await flushReact(4);

    const cardA = findContactCard(container, 'Alice Client');
    const cardB = findContactCard(container, 'Bob Client');
    assert.ok(
      findElements(cardB, (el) => el.tagName === 'SPAN' && el.className.includes('bg-rose-500') && el.textContent === '1').length === 1,
      'Bob unread=1 must NEVER be cleared by Alice slow outbound confirm after closing A'
    );
    assert.ok(
      findElements(cardA, (el) => el.tagName === 'SPAN' && el.className.includes('bg-rose-500') && el.textContent === '1').length === 1,
      'Alice new unread=1 arrived after switching away must NOT be cleared by slow outbound confirm'
    );

    // Part 2: Click Bob (clears B unread), send slow outbound on Bob, switch back to Carol, Bob gets newer inbound (sent_at=isoAt(60)), then Bob's older slow confirm (sent_at=isoAt(40)) arrives
    await act(async () => {
      findContactCard(container, 'Bob Client').click();
    });
    await flushReact(4);
    await act(async () => {
      setInputValue(findPrimaryTextarea(container), 'SLOW_OUT_B');
    });
    await act(async () => {
      findSubmitButton(container).click();
    });
    await flushReact(2);

    await act(async () => {
      findContactCard(container, 'Carol Client').click();
    });
    await flushReact(4);

    await act(async () => {
      emitWSEvent({
        type: 'message.new',
        payload: {
          contact_id: 2,
          channel_id: CHANNEL_QR.id,
          channel_name: CHANNEL_QR.name,
          channel_type: 'personal_qr',
          share_mode: 'shared_main',
          last_msg_preview: 'B_NEWER_INBOUND_60',
          last_msg_sent_at: isoAt(60),
          message: {
            id: 990,
            contact_id: 2,
            channel_id: CHANNEL_QR.id,
            channel_name: CHANNEL_QR.name,
            channel_type: 'personal_qr',
            share_mode: 'shared_main',
            direction: 'in',
            source: 'customer',
            msg_type: 'text',
            content: 'B_NEWER_INBOUND_60',
            sent_at: isoAt(60),
            ack_status: 'read',
          },
        },
      });
    });
    await flushReact(4);

    bobPostDeferred.resolve(
      makeJsonResponse({
        message: {
          id: 985,
          contact_id: 2,
          channel_id: CHANNEL_QR.id,
          direction: 'out',
          msg_type: 'text',
          content: 'SLOW_OUT_B',
          sent_at: isoAt(40),
          ack_status: 'sent',
        },
      })
    );
    await flushReact(4);

    const cardBAfterSlow = findContactCard(container, 'Bob Client');
    assert.ok(cardBAfterSlow.textContent.includes('B_NEWER_INBOUND_60'));
    assert.ok(cardBAfterSlow.textContent.includes('[待回]'));
    assert.ok(
      findElements(cardBAfterSlow, (el) => el.tagName === 'SPAN' && el.className.includes('bg-rose-500') && el.textContent === '1').length === 1,
      'Bob newer unread=1 must be preserved when older slow outbound confirmation finishes'
    );

    console.log('[PASS] testSlowOutboundConfirmPreservesNewerUnreadAfterSwitchingAway');
  } finally {
    await unmount();
  }
}

function getContactUnreadBadgeCount(card: MiniElement): number {
  const badges = findElements(
    card,
    (el) => el.tagName === 'SPAN' && el.className.includes('bg-rose-500')
  );
  if (badges.length === 0) return 0;
  return Number(badges[0].textContent.trim() || '0');
}

async function waitMs(ms: number) {
  await act(async () => {
    await new Promise((r) => setTimeout(r, ms));
  });
  await flushReact(4);
}

async function testUnreadOverlapLateInboundSameTimestampDupReplayPartialFullAndOver50() {
  const baseMs = Date.UTC(2026, 3, 1, 12, 0, 0);
  const isoAt = (secOffset: number) => new Date(baseMs + secOffset * 1000).toISOString();

  const contactA = {
    ...CONTACT_A,
    unread_count: 0,
    last_msg_preview: 'A_INIT',
    last_msg_direction: 'out',
    last_msg_at: '12:00',
    last_msg_sent_at: isoAt(10),
  };

  let nextContactsGetDeferred: Deferred<Response> | null = null;
  let authoritativeB = {
    ...CONTACT_B,
    unread_count: 2,
    last_msg_preview: 'B_LATEST_PREVIEW',
    last_msg_direction: 'in',
    last_msg_at: '12:01',
    last_msg_sent_at: isoAt(100),
  };
  let contactsGetCount = 0;

  installFetchMock(async (req) => {
    if (req.url.startsWith('/api/v1/contacts') && !req.url.includes('/contacts/')) {
      contactsGetCount++;
      if (nextContactsGetDeferred) {
        const d = nextContactsGetDeferred;
        nextContactsGetDeferred = null;
        return d.promise;
      }
      return makeJsonResponse({ contacts: [contactA, { ...authoritativeB }] });
    }
    if (req.url.startsWith('/api/v1/contacts/1/timeline')) {
      return makeJsonResponse(makeTimelinePayload(contactA, { inferredLang: '__RAW__' }));
    }
    if (req.url.startsWith('/api/v1/contacts/2/timeline')) {
      return makeJsonResponse(makeTimelinePayload(authoritativeB, { inferredLang: '__RAW__' }));
    }
    const base = defaultStaticRoutes(req.url, 'direct');
    if (base) return base;
    return makeJsonResponse({});
  });

  const emitInboundForB = (
    id: number,
    sentSec: number,
    content: string,
    summaryPreview: string,
    summarySec: number
  ) => {
    emitWSEvent({
      type: 'message.new',
      payload: {
        contact_id: 2,
        channel_id: CHANNEL_QR.id,
        channel_name: CHANNEL_QR.name,
        channel_type: 'personal_qr',
        share_mode: 'shared_main',
        last_msg_preview: summaryPreview,
        last_msg_at: '12:02',
        last_msg_sent_at: isoAt(summarySec),
        message: {
          id,
          contact_id: 2,
          channel_id: CHANNEL_QR.id,
          channel_name: CHANNEL_QR.name,
          channel_type: 'personal_qr',
          share_mode: 'shared_main',
          direction: 'in',
          source: 'customer',
          msg_type: 'text',
          content,
          sent_at: isoAt(sentSec),
          ack_status: 'read',
        },
      },
    });
  };

  seedStore({ profileDrawerOpen: false });
  const { container, unmount } = await mountComponent(<InboxThreeColumn />);
  try {
    let cardB = findContactCard(container, 'Bob Client');
    assert.equal(getContactUnreadBadgeCount(cardB), 2);
    assert.ok(cardB.textContent.includes('B_LATEST_PREVIEW'));

    // 1. Late live inbound (sent_at=50 < preview sent_at=100) while stale GET is in flight
    const staleGet1 = createDeferred<Response>();
    nextContactsGetDeferred = staleGet1;
    await act(async () => {
      useAppStore.setState((s) => ({ inboxSyncTick: s.inboxSyncTick + 1 }));
    });
    await flushReact(2);

    await act(async () => {
      emitInboundForB(2001, 50, 'B_LATE_OLDER_INBOUND', 'B_LATEST_PREVIEW', 100);
    });
    await flushReact(4);

    cardB = findContactCard(container, 'Bob Client');
    assert.equal(getContactUnreadBadgeCount(cardB), 3, 'Live late inbound must increment badge to 3');
    assert.ok(cardB.textContent.includes('B_LATEST_PREVIEW'), 'Late inbound must not regress preview');

    // Old GET snapshot still has unread_count=2
    authoritativeB = { ...authoritativeB, unread_count: 3 };
    const getsBeforeResolve1 = contactsGetCount;
    staleGet1.resolve(
      makeJsonResponse({
        contacts: [
          contactA,
          {
            ...CONTACT_B,
            unread_count: 2,
            last_msg_preview: 'B_LATEST_PREVIEW',
            last_msg_direction: 'in',
            last_msg_at: '12:01',
            last_msg_sent_at: isoAt(100),
          },
        ],
      })
    );
    await flushReact(6);

    cardB = findContactCard(container, 'Bob Client');
    assert.equal(
      getContactUnreadBadgeCount(cardB),
      3,
      'Stale GET snapshot must preserve live unread_count=3 despite sent_at < server preview sent_at'
    );
    assert.ok(cardB.textContent.includes('B_LATEST_PREVIEW'), 'Preview must stay B_LATEST_PREVIEW');

    // Coalesced reconcile GET runs once and converges; no repeated polling afterward
    await waitMs(450);
    assert.equal(
      contactsGetCount,
      getsBeforeResolve1 + 1,
      'Expected exactly 1 coalesced reconcile GET after overlap'
    );
    cardB = findContactCard(container, 'Bob Client');
    assert.equal(getContactUnreadBadgeCount(cardB), 3);

    await waitMs(450);
    assert.equal(
      contactsGetCount,
      getsBeforeResolve1 + 1,
      'Must not poll or trigger repeated GETs after reconcile'
    );

    // 2. Two distinct IDs with identical sent_at and identical preview + duplicate replay
    authoritativeB = {
      ...CONTACT_B,
      unread_count: 3,
      last_msg_preview: 'SAME_TEXT',
      last_msg_direction: 'in',
      last_msg_at: '12:02',
      last_msg_sent_at: isoAt(120),
    };
    await act(async () => {
      useAppStore.setState((s) => ({ inboxSyncTick: s.inboxSyncTick + 1 }));
    });
    await flushReact(4);

    const staleGet2 = createDeferred<Response>();
    nextContactsGetDeferred = staleGet2;
    await act(async () => {
      useAppStore.setState((s) => ({ inboxSyncTick: s.inboxSyncTick + 1 }));
    });
    await flushReact(2);

    await act(async () => {
      emitInboundForB(2010, 120, 'SAME_TEXT', 'SAME_TEXT', 120);
      emitInboundForB(2011, 120, 'SAME_TEXT', 'SAME_TEXT', 120);
      emitInboundForB(2010, 120, 'SAME_TEXT', 'SAME_TEXT', 120); // duplicate replay
    });
    await flushReact(4);

    cardB = findContactCard(container, 'Bob Client');
    assert.equal(
      getContactUnreadBadgeCount(cardB),
      5,
      'Two distinct IDs with same time+preview must count as +2, and duplicate replay must not add'
    );

    authoritativeB = { ...authoritativeB, unread_count: 5 };
    staleGet2.resolve(
      makeJsonResponse({
        contacts: [
          contactA,
          {
            ...CONTACT_B,
            unread_count: 3,
            last_msg_preview: 'SAME_TEXT',
            last_msg_direction: 'in',
            last_msg_at: '12:02',
            last_msg_sent_at: isoAt(120),
          },
        ],
      })
    );
    await flushReact(6);
    assert.equal(getContactUnreadBadgeCount(findContactCard(container, 'Bob Client')), 5);

    await waitMs(450);
    assert.equal(getContactUnreadBadgeCount(findContactCard(container, 'Bob Client')), 5);

    const getsBeforePostReconcileReplay = contactsGetCount;
    await act(async () => {
      emitInboundForB(2011, 120, 'SAME_TEXT', 'SAME_TEXT', 120); // replay after reconcile
    });
    await flushReact(4);
    assert.equal(
      getContactUnreadBadgeCount(findContactCard(container, 'Bob Client')),
      5,
      'Duplicate replay after reconcile must remain idempotent'
    );
    assert.equal(contactsGetCount, getsBeforePostReconcileReplay);

    // 3a. Overlapping GET already includes ALL real-time events -> no double count
    const staleGetAllIncluded = createDeferred<Response>();
    nextContactsGetDeferred = staleGetAllIncluded;
    await act(async () => {
      useAppStore.setState((s) => ({ inboxSyncTick: s.inboxSyncTick + 1 }));
    });
    await flushReact(2);

    await act(async () => {
      emitInboundForB(2020, 130, 'INC_ALL_1', 'INC_ALL_1', 130);
      emitInboundForB(2021, 131, 'INC_ALL_2', 'INC_ALL_2', 131);
    });
    await flushReact(4);
    assert.equal(getContactUnreadBadgeCount(findContactCard(container, 'Bob Client')), 7);

    authoritativeB = {
      ...CONTACT_B,
      unread_count: 7,
      last_msg_preview: 'INC_ALL_2',
      last_msg_direction: 'in',
      last_msg_sent_at: isoAt(131),
    };
    staleGetAllIncluded.resolve(makeJsonResponse({ contacts: [contactA, { ...authoritativeB }] }));
    await flushReact(6);
    assert.equal(
      getContactUnreadBadgeCount(findContactCard(container, 'Bob Client')),
      7,
      'Overlapping GET already containing all WS events must stay 7 (no double count to 9)'
    );
    await waitMs(450);
    assert.equal(getContactUnreadBadgeCount(findContactCard(container, 'Bob Client')), 7);

    // 3b. Overlapping GET contains PARTIAL events (8 vs 9) and reconcile converges to authoritative 10
    const staleGetPartial = createDeferred<Response>();
    nextContactsGetDeferred = staleGetPartial;
    await act(async () => {
      useAppStore.setState((s) => ({ inboxSyncTick: s.inboxSyncTick + 1 }));
    });
    await flushReact(2);

    await act(async () => {
      emitInboundForB(2030, 140, 'PARTIAL_1', 'PARTIAL_1', 140);
      emitInboundForB(2031, 141, 'PARTIAL_2', 'PARTIAL_2', 141);
    });
    await flushReact(4);
    assert.equal(getContactUnreadBadgeCount(findContactCard(container, 'Bob Client')), 9);

    authoritativeB = {
      ...CONTACT_B,
      unread_count: 10,
      last_msg_preview: 'PARTIAL_2_PLUS_MISSED',
      last_msg_direction: 'in',
      last_msg_sent_at: isoAt(142),
    };
    const getsBeforePartialResolve = contactsGetCount;
    staleGetPartial.resolve(
      makeJsonResponse({
        contacts: [
          contactA,
          {
            ...CONTACT_B,
            unread_count: 8,
            last_msg_preview: 'PARTIAL_1',
            last_msg_direction: 'in',
            last_msg_sent_at: isoAt(140),
          },
        ],
      })
    );
    await flushReact(6);
    assert.equal(
      getContactUnreadBadgeCount(findContactCard(container, 'Bob Client')),
      9,
      'During conflict window after partial GET, live count=9 must be preserved (neither 8 nor 10)'
    );

    await waitMs(450);
    assert.equal(contactsGetCount, getsBeforePartialResolve + 1);
    assert.equal(
      getContactUnreadBadgeCount(findContactCard(container, 'Bob Client')),
      10,
      'Coalesced reconcile GET must converge to authoritative count=10'
    );
    await waitMs(450);
    assert.equal(contactsGetCount, getsBeforePartialResolve + 1);

    // 4. Over 50 messages (55 distinct IDs + 1 duplicate replay) during GET overlap
    const staleGet55 = createDeferred<Response>();
    nextContactsGetDeferred = staleGet55;
    await act(async () => {
      useAppStore.setState((s) => ({ inboxSyncTick: s.inboxSyncTick + 1 }));
    });
    await flushReact(2);

    await act(async () => {
      for (let i = 1; i <= 55; i++) {
        emitInboundForB(3000 + i, 200 + i, `BURST_${i}`, `BURST_${i}`, 200 + i);
      }
      emitInboundForB(3025, 225, 'BURST_25', 'BURST_25', 225); // duplicate inside burst
    });
    await flushReact(4);
    assert.equal(
      getContactUnreadBadgeCount(findContactCard(container, 'Bob Client')),
      65,
      '55 distinct inbound WS messages on base 10 must produce unread=65'
    );

    const getsBefore55Resolve = contactsGetCount;
    authoritativeB = {
      ...CONTACT_B,
      unread_count: 65,
      last_msg_preview: 'BURST_55',
      last_msg_direction: 'in',
      last_msg_sent_at: isoAt(255),
    };
    staleGet55.resolve(
      makeJsonResponse({
        contacts: [
          contactA,
          {
            ...CONTACT_B,
            unread_count: 10,
            last_msg_preview: 'PARTIAL_2_PLUS_MISSED',
            last_msg_direction: 'in',
            last_msg_sent_at: isoAt(142),
          },
        ],
      })
    );
    await flushReact(6);
    assert.equal(
      getContactUnreadBadgeCount(findContactCard(container, 'Bob Client')),
      65,
      'Over 50 messages (55) during GET overlap must NOT be truncated at 50'
    );

    await waitMs(450);
    assert.equal(contactsGetCount, getsBefore55Resolve + 1);
    assert.equal(getContactUnreadBadgeCount(findContactCard(container, 'Bob Client')), 65);

    console.log('[PASS] testUnreadOverlapLateInboundSameTimestampDupReplayPartialFullAndOver50');
  } finally {
    await unmount();
  }
}

async function testGroupDualChannelMobileAppCorrectionPreservesOtherUnreadsAndIsIdempotent() {
  const baseMs = Date.UTC(2026, 3, 1, 14, 0, 0);
  const isoAt = (secOffset: number) => new Date(baseMs + secOffset * 1000).toISOString();

  const CHANNEL_PRIVATE = {
    id: 12,
    name: 'Private QR 12',
    phone: '+86138000012',
    channel_type: 'personal_qr',
    share_mode: 'bound_private',
    status: 'connected',
  };

  const contactA = {
    ...CONTACT_A,
    unread_count: 2,
    last_msg_preview: 'A_UNREAD_2',
    last_msg_direction: 'in',
    last_msg_at: '14:00',
    last_msg_sent_at: isoAt(50),
  };

  let groupAuth = {
    ...CONTACT_B,
    display_name: 'VIP Group G',
    is_group: true,
    member_count: 4,
    unread_count: 2,
    last_msg_preview: 'Customer: q2',
    last_msg_direction: 'in',
    last_msg_at: '14:01',
    last_msg_sent_at: isoAt(100),
    last_channel_mode: 'shared_main',
    last_channel_type: 'personal_qr',
    has_shared_main: true,
    has_private_channel: true,
  };

  let nextContactsGetDeferred: Deferred<Response> | null = null;
  const requests = installFetchMock(async (req) => {
    if (req.url.startsWith('/api/v1/contacts') && !req.url.includes('/contacts/')) {
      if (nextContactsGetDeferred) {
        const d = nextContactsGetDeferred;
        nextContactsGetDeferred = null;
        return d.promise;
      }
      return makeJsonResponse({ contacts: [contactA, { ...groupAuth }] });
    }
    if (req.url.startsWith('/api/v1/contacts/1/timeline')) {
      return makeJsonResponse(makeTimelinePayload(contactA, { inferredLang: '__RAW__' }));
    }
    if (req.url.startsWith('/api/v1/contacts/2/timeline')) {
      return makeJsonResponse(makeTimelinePayload(groupAuth, { inferredLang: '__RAW__' }));
    }
    const base = defaultStaticRoutes(req.url, 'direct');
    if (base) return base;
    return makeJsonResponse({});
  });

  seedStore({ profileDrawerOpen: false });
  const { container, unmount } = await mountComponent(<InboxThreeColumn />);
  try {
    // Auto-peeked Contact A must NOT clear unread or POST /read on mount
    assert.ok(
      requests.some((r) => r.url === '/api/v1/contacts/1/timeline?peek=1'),
      'Initial mount must use ?peek=1 for auto-selected Contact A'
    );
    assert.equal(
      requests.filter((r) => r.url.endsWith('/read')).length,
      0,
      'Auto-peek must not send POST /read'
    );
    assert.equal(getContactUnreadBadgeCount(findContactCard(container, 'Alice Client')), 2);
    assert.equal(getContactUnreadBadgeCount(findContactCard(container, 'VIP Group G')), 2);

    // 1. Latest-message dual-channel upgrade + GET overlap + replay idempotency
    const staleGetGroup = createDeferred<Response>();
    nextContactsGetDeferred = staleGetGroup;
    await act(async () => {
      useAppStore.setState((s) => ({ inboxSyncTick: s.inboxSyncTick + 1 }));
    });
    await flushReact(2);

    await act(async () => {
      emitWSEvent({
        type: 'message.new',
        payload: {
          contact_id: 2,
          is_group: true,
          channel_id: CHANNEL_QR.id,
          channel_name: CHANNEL_QR.name,
          channel_type: 'personal_qr',
          share_mode: 'shared_main',
          last_msg_preview: 'SalesPhone: Self group reply',
          last_msg_at: '14:02',
          last_msg_sent_at: isoAt(110),
          message: {
            id: 4001,
            contact_id: 2,
            channel_id: CHANNEL_QR.id,
            channel_name: CHANNEL_QR.name,
            channel_type: 'personal_qr',
            share_mode: 'shared_main',
            direction: 'in',
            source: 'customer',
            msg_type: 'text',
            content: 'Self group reply',
            sent_at: isoAt(110),
            ack_status: 'read',
          },
        },
      });
    });
    await flushReact(4);
    assert.equal(getContactUnreadBadgeCount(findContactCard(container, 'VIP Group G')), 3);

    // Same message.id=4001 corrected to out/mobile_app (even without explicit unread_delta)
    await act(async () => {
      emitWSEvent({
        type: 'message.new',
        payload: {
          contact_id: 2,
          is_group: true,
          channel_id: CHANNEL_PRIVATE.id,
          channel_name: CHANNEL_PRIVATE.name,
          channel_type: 'personal_qr',
          share_mode: 'bound_private',
          last_msg_preview: 'Self group reply',
          last_msg_at: '14:02',
          last_msg_sent_at: isoAt(110),
          message: {
            id: 4001,
            contact_id: 2,
            channel_id: CHANNEL_PRIVATE.id,
            channel_name: CHANNEL_PRIVATE.name,
            channel_type: 'personal_qr',
            share_mode: 'bound_private',
            direction: 'out',
            source: 'mobile_app',
            msg_type: 'text',
            content: 'Self group reply',
            sent_at: isoAt(110),
            ack_status: 'sent',
          },
        },
      });
    });
    await flushReact(4);

    let cardG = findContactCard(container, 'VIP Group G');
    assert.equal(
      getContactUnreadBadgeCount(cardG),
      2,
      'Group dual-channel mobile_app correction must decrement only 1 (preserving other 2 unreads)'
    );
    assert.ok(cardG.textContent.includes('✓✓'), 'Upgraded message must update direction to out');
    assert.ok(
      findElements(
        cardG,
        (el) => el.tagName === 'SPAN' && el.getAttribute('title') === '个人扫码私号进线'
      ).length === 1,
      'Upgraded message must update channel badge to bound_private'
    );

    // Replay corrected out/mobile_app and stale in for 4001 -> strictly idempotent (stays 2)
    await act(async () => {
      emitWSEvent({
        type: 'message.new',
        payload: {
          contact_id: 2,
          is_group: true,
          channel_id: CHANNEL_PRIVATE.id,
          channel_type: 'personal_qr',
          share_mode: 'bound_private',
          last_msg_preview: 'Self group reply',
          last_msg_sent_at: isoAt(110),
          reclassified_from_inbound: true,
          unread_delta: -1,
          message: {
            id: 4001,
            contact_id: 2,
            channel_id: CHANNEL_PRIVATE.id,
            direction: 'out',
            source: 'mobile_app',
            msg_type: 'text',
            content: 'Self group reply',
            sent_at: isoAt(110),
            ack_status: 'sent',
          },
        },
      });
      emitWSEvent({
        type: 'message.new',
        payload: {
          contact_id: 2,
          is_group: true,
          channel_id: CHANNEL_QR.id,
          channel_type: 'personal_qr',
          share_mode: 'shared_main',
          last_msg_preview: 'SalesPhone: Self group reply',
          last_msg_sent_at: isoAt(110),
          message: {
            id: 4001,
            contact_id: 2,
            channel_id: CHANNEL_QR.id,
            direction: 'in',
            source: 'customer',
            msg_type: 'text',
            content: 'Self group reply',
            sent_at: isoAt(110),
            ack_status: 'read',
          },
        },
      });
    });
    await flushReact(4);
    assert.equal(
      getContactUnreadBadgeCount(findContactCard(container, 'VIP Group G')),
      2,
      'Replaying upgraded out/mobile_app or original in frame must be idempotent'
    );
    cardG = findContactCard(container, 'VIP Group G');
    assert.ok(
      cardG.textContent.includes('✓✓') && !cardG.textContent.includes('[待回]'),
      'Card must keep outbound ✓✓ after replaying stale inbound frame for corrected message'
    );
    assert.ok(
      cardG.textContent.includes('Self group reply') &&
        !cardG.textContent.includes('SalesPhone: Self group reply'),
      'Card must keep outbound preview after replaying stale inbound frame'
    );
    assert.equal(
      findElements(
        cardG,
        (el) => el.tagName === 'SPAN' && el.getAttribute('title') === '个人扫码私号进线'
      ).length,
      1,
      'Card must keep bound_private channel badge after replaying stale inbound frame'
    );
    assert.equal(
      findElements(
        cardG,
        (el) => el.tagName === 'SPAN' && el.getAttribute('title') === '团队扫码主号进线'
      ).length,
      0,
      'Card must not regress channel badge to shared_main after replaying stale inbound frame'
    );

    // Resolve stale GET with pre-correction unread=3 -> must stay 2, then reconcile GET returns 2
    groupAuth = {
      ...groupAuth,
      unread_count: 2,
      last_msg_preview: 'Self group reply',
      last_msg_direction: 'out',
      last_msg_sent_at: isoAt(110),
      last_channel_mode: 'bound_private',
    };
    staleGetGroup.resolve(
      makeJsonResponse({
        contacts: [
          contactA,
          {
            ...groupAuth,
            unread_count: 3,
            last_msg_preview: 'SalesPhone: Self group reply',
            last_msg_direction: 'in',
            last_channel_mode: 'shared_main',
          },
        ],
      })
    );
    await flushReact(6);
    assert.equal(
      getContactUnreadBadgeCount(findContactCard(container, 'VIP Group G')),
      2,
      'Stale GET snapshot must not overwrite corrected group unread=2'
    );
    await waitMs(450);
    assert.equal(getContactUnreadBadgeCount(findContactCard(container, 'VIP Group G')), 2);

    // 2. Older-message dual-channel upgrade when a newer customer message arrived first
    await act(async () => {
      emitWSEvent({
        type: 'message.new',
        payload: {
          contact_id: 2,
          is_group: true,
          channel_id: CHANNEL_QR.id,
          channel_type: 'personal_qr',
          share_mode: 'shared_main',
          last_msg_preview: 'Self earlier msg',
          last_msg_sent_at: isoAt(120),
          message: {
            id: 4002,
            contact_id: 2,
            channel_id: CHANNEL_QR.id,
            direction: 'in',
            source: 'customer',
            msg_type: 'text',
            content: 'Self earlier msg',
            sent_at: isoAt(120),
            ack_status: 'read',
          },
        },
      });
      emitWSEvent({
        type: 'message.new',
        payload: {
          contact_id: 2,
          is_group: true,
          channel_id: CHANNEL_QR.id,
          channel_type: 'personal_qr',
          share_mode: 'shared_main',
          last_msg_preview: 'Customer newest',
          last_msg_sent_at: isoAt(130),
          message: {
            id: 4003,
            contact_id: 2,
            channel_id: CHANNEL_QR.id,
            direction: 'in',
            source: 'customer',
            msg_type: 'text',
            content: 'Customer newest',
            sent_at: isoAt(130),
            ack_status: 'read',
          },
        },
      });
    });
    await flushReact(4);
    assert.equal(getContactUnreadBadgeCount(findContactCard(container, 'VIP Group G')), 4);

    // Now older id=4002 upgrades to out/mobile_app while latest summary remains 'Customer newest'
    await act(async () => {
      emitWSEvent({
        type: 'message.new',
        payload: {
          contact_id: 2,
          is_group: true,
          channel_id: CHANNEL_PRIVATE.id,
          channel_type: 'personal_qr',
          share_mode: 'bound_private',
          last_msg_preview: 'Customer newest',
          last_msg_sent_at: isoAt(130),
          reclassified_from_inbound: true,
          unread_delta: -1,
          message: {
            id: 4002,
            contact_id: 2,
            channel_id: CHANNEL_PRIVATE.id,
            direction: 'out',
            source: 'mobile_app',
            msg_type: 'text',
            content: 'Self earlier msg',
            sent_at: isoAt(120),
            ack_status: 'sent',
          },
        },
      });
    });
    await flushReact(4);
    cardG = findContactCard(container, 'VIP Group G');
    assert.equal(
      getContactUnreadBadgeCount(cardG),
      3,
      'Older message mobile_app upgrade must decrement unread by 1 even when summary does not advance'
    );
    assert.ok(cardG.textContent.includes('Customer newest'), 'Newer customer preview must stay intact');
    assert.ok(cardG.textContent.includes('[待回]'), 'Newer customer inbound direction must stay intact');

    // Replay older upgrade 4002 -> stays 3
    await act(async () => {
      emitWSEvent({
        type: 'message.new',
        payload: {
          contact_id: 2,
          is_group: true,
          channel_id: CHANNEL_PRIVATE.id,
          channel_type: 'personal_qr',
          share_mode: 'bound_private',
          last_msg_preview: 'Customer newest',
          last_msg_sent_at: isoAt(130),
          reclassified_from_inbound: true,
          unread_delta: -1,
          message: {
            id: 4002,
            contact_id: 2,
            channel_id: CHANNEL_PRIVATE.id,
            direction: 'out',
            source: 'mobile_app',
            msg_type: 'text',
            content: 'Self earlier msg',
            sent_at: isoAt(120),
            ack_status: 'sent',
          },
        },
      });
    });
    await flushReact(4);
    assert.equal(getContactUnreadBadgeCount(findContactCard(container, 'VIP Group G')), 3);

    // 3. Pre-mount inbound upgraded on backend -> unseen id=4099 with reclassified_from_inbound & unread_delta=-1
    await act(async () => {
      emitWSEvent({
        type: 'message.new',
        payload: {
          contact_id: 2,
          is_group: true,
          channel_id: CHANNEL_PRIVATE.id,
          channel_type: 'personal_qr',
          share_mode: 'bound_private',
          last_msg_preview: 'Customer newest',
          last_msg_sent_at: isoAt(130),
          reclassified_from_inbound: true,
          unread_delta: -1,
          message: {
            id: 4099,
            contact_id: 2,
            channel_id: CHANNEL_PRIVATE.id,
            direction: 'out',
            source: 'mobile_app',
            msg_type: 'text',
            content: 'Pre-mount upgraded msg',
            sent_at: isoAt(90),
            ack_status: 'sent',
          },
        },
      });
    });
    await flushReact(4);
    assert.equal(
      getContactUnreadBadgeCount(findContactCard(container, 'VIP Group G')),
      2,
      'Pre-mount inbound upgraded on backend must decrement unread by 1'
    );
    await act(async () => {
      emitWSEvent({
        type: 'message.new',
        payload: {
          contact_id: 2,
          is_group: true,
          channel_id: CHANNEL_PRIVATE.id,
          channel_type: 'personal_qr',
          share_mode: 'bound_private',
          last_msg_preview: 'Customer newest',
          last_msg_sent_at: isoAt(130),
          reclassified_from_inbound: true,
          unread_delta: -1,
          message: {
            id: 4099,
            contact_id: 2,
            channel_id: CHANNEL_PRIVATE.id,
            direction: 'out',
            source: 'mobile_app',
            msg_type: 'text',
            content: 'Pre-mount upgraded msg',
            sent_at: isoAt(90),
            ack_status: 'sent',
          },
        },
      });
    });
    await flushReact(4);
    assert.equal(getContactUnreadBadgeCount(findContactCard(container, 'VIP Group G')), 2);

    // 4. Brand-new mobile_app outbound (not reclassified) must preserve group unread=2
    await act(async () => {
      emitWSEvent({
        type: 'message.new',
        payload: {
          contact_id: 2,
          is_group: true,
          channel_id: CHANNEL_PRIVATE.id,
          channel_type: 'personal_qr',
          share_mode: 'bound_private',
          last_msg_preview: 'Fresh phone outbound',
          last_msg_sent_at: isoAt(150),
          message: {
            id: 4100,
            contact_id: 2,
            channel_id: CHANNEL_PRIVATE.id,
            direction: 'out',
            source: 'mobile_app',
            msg_type: 'text',
            content: 'Fresh phone outbound',
            sent_at: isoAt(150),
            ack_status: 'sent',
          },
        },
      });
    });
    await flushReact(4);
    assert.equal(
      getContactUnreadBadgeCount(findContactCard(container, 'VIP Group G')),
      2,
      'Brand-new mobile_app outbound must not clear or decrement existing group unreads'
    );

    // Delayed inbound echo of brand-new mobile_app outbound id=4100 must not regress card or unread
    await act(async () => {
      emitWSEvent({
        type: 'message.new',
        payload: {
          contact_id: 2,
          is_group: true,
          channel_id: CHANNEL_QR.id,
          channel_type: 'personal_qr',
          share_mode: 'shared_main',
          last_msg_preview: 'SalesPhone: Fresh phone outbound',
          last_msg_sent_at: isoAt(150),
          message: {
            id: 4100,
            contact_id: 2,
            channel_id: CHANNEL_QR.id,
            channel_type: 'personal_qr',
            share_mode: 'shared_main',
            direction: 'in',
            source: 'customer',
            msg_type: 'text',
            content: 'Fresh phone outbound',
            sent_at: isoAt(150),
            ack_status: 'read',
          },
        },
      });
    });
    await flushReact(4);
    cardG = findContactCard(container, 'VIP Group G');
    assert.equal(getContactUnreadBadgeCount(cardG), 2);
    assert.ok(
      cardG.textContent.includes('✓✓') && !cardG.textContent.includes('[待回]'),
      'Delayed inbound echo of mobile_app outbound must not regress card direction'
    );
    assert.ok(
      cardG.textContent.includes('Fresh phone outbound') &&
        !cardG.textContent.includes('SalesPhone: Fresh phone outbound'),
      'Delayed inbound echo of mobile_app outbound must not regress card preview'
    );
    assert.equal(
      findElements(
        cardG,
        (el) => el.tagName === 'SPAN' && el.getAttribute('title') === '个人扫码私号进线'
      ).length,
      1,
      'Delayed inbound echo of mobile_app outbound must keep bound_private badge'
    );

    // Active read semantics preserved: clicking auto-peeked A clears A to 0 and calls POST /read
    await act(async () => {
      findContactCard(container, 'Alice Client').click();
    });
    await flushReact(4);
    assert.equal(getContactUnreadBadgeCount(findContactCard(container, 'Alice Client')), 0);
    assert.equal(
      requests.filter((r) => r.url === '/api/v1/contacts/1/read' && r.method === 'POST').length,
      1,
      'Clicking auto-peeked A must clear unread and POST /read'
    );

    // Clicking Group G clears G to 0 and fetches non-peek timeline
    await act(async () => {
      findContactCard(container, 'VIP Group G').click();
    });
    await flushReact(4);
    assert.equal(getContactUnreadBadgeCount(findContactCard(container, 'VIP Group G')), 0);
    assert.ok(
      requests.some((r) => r.url === '/api/v1/contacts/2/timeline'),
      'Clicking Group G must load non-peek timeline'
    );

    console.log('[PASS] testGroupDualChannelMobileAppCorrectionPreservesOtherUnreadsAndIsIdempotent');
  } finally {
    await unmount();
  }
}

async function testGroupSelectedTimelineAndCardRetainMobileOutboundOnStaleInboundReplay() {
  const baseMs = Date.now();
  const isoAt = (secOffset: number) => new Date(baseMs + secOffset * 1000).toISOString();
  const isoAgo = (msAgo: number) => new Date(baseMs - msAgo).toISOString();
  const HOUR = 3600 * 1000;

  const CHANNEL_PRIVATE = {
    id: 12,
    name: 'Private QR 12',
    phone: '+86138000012',
    channel_type: 'personal_qr',
    share_mode: 'bound_private',
    status: 'connected',
  };
  const CHANNEL_WABA = {
    id: 13,
    name: 'WABA 13',
    phone: '+86138000013',
    channel_type: 'waba_api',
    share_mode: 'shared_main',
    status: 'connected',
  };

  let groupAuth = {
    ...CONTACT_B,
    id: 2,
    display_name: 'VIP Group G',
    is_group: true,
    member_count: 4,
    unread_count: 2,
    last_msg_preview: 'Customer: q2',
    last_msg_direction: 'in',
    last_msg_at: '14:01',
    last_msg_sent_at: isoAt(100),
    last_channel_mode: 'shared_main',
    last_channel_type: 'personal_qr',
    has_shared_main: true,
    has_private_channel: true,
    has_waba_api: true,
  };
  const contactA = {
    ...CONTACT_A,
    unread_count: 1,
    last_msg_preview: 'A_UNREAD_1',
    last_msg_direction: 'in',
    last_msg_at: '14:00',
    last_msg_sent_at: isoAt(50),
  };

  const requests = installFetchMock(async (req) => {
    if (req.url.startsWith('/api/v1/contacts') && !req.url.includes('/contacts/')) {
      return makeJsonResponse({ contacts: [{ ...groupAuth }, contactA] });
    }
    if (req.url.startsWith('/api/v1/contacts/2/timeline')) {
      return makeJsonResponse({
        ...makeTimelinePayload(groupAuth, {
          inferredLang: '__RAW__',
          messages: [
            {
              id: 3998,
              contact_id: 2,
              channel_id: CHANNEL_PRIVATE.id,
              channel_name: CHANNEL_PRIVATE.name,
              channel_type: 'personal_qr',
              share_mode: 'bound_private',
              direction: 'out',
              source: 'mobile_app',
              msg_type: 'text',
              content: 'Preloaded mobile outbound',
              sent_at: isoAt(95),
              ack_status: 'sent',
            },
            {
              id: 3999,
              contact_id: 2,
              channel_id: CHANNEL_QR.id,
              channel_name: CHANNEL_QR.name,
              channel_type: 'personal_qr',
              share_mode: 'shared_main',
              direction: 'in',
              source: 'customer',
              msg_type: 'text',
              content: 'Customer: q2',
              sent_at: isoAt(100),
              ack_status: 'read',
            },
          ],
        }),
        sendable_channels: [CHANNEL_QR, CHANNEL_PRIVATE, CHANNEL_WABA],
        default_channel_id: CHANNEL_WABA.id,
        channel_windows: [
          {
            channel_id: CHANNEL_QR.id,
            channel_type: 'personal_qr',
            has_history: true,
            can_reach: true,
            window_open: true,
            window_remaining_sec: 0,
          },
          {
            channel_id: CHANNEL_PRIVATE.id,
            channel_type: 'personal_qr',
            has_history: true,
            can_reach: true,
            window_open: true,
            window_remaining_sec: 0,
          },
          {
            channel_id: CHANNEL_WABA.id,
            channel_type: 'waba_api',
            requires_24h_window: true,
            last_inbound_at: isoAgo(26 * HOUR),
            has_history: true,
            has_inbound: true,
            can_reach: true,
            window_open: false,
            window_remaining_sec: 0,
          },
        ],
      });
    }
    if (req.url.startsWith('/api/v1/contacts/1/timeline')) {
      return makeJsonResponse(makeTimelinePayload(contactA, { inferredLang: '__RAW__' }));
    }
    const base = defaultStaticRoutes(req.url, 'direct');
    if (base) return base;
    return makeJsonResponse({});
  });

  seedStore({ profileDrawerOpen: false });
  const { container, unmount } = await mountComponent(<InboxThreeColumn />);
  try {
    // Sub-scenario A: Group G is auto-selected (?peek=1, unread=2) with open timeline
    assert.ok(
      requests.some((r) => r.url === '/api/v1/contacts/2/timeline?peek=1'),
      'Expected VIP Group G to be auto-selected with ?peek=1'
    );
    assert.equal(getContactUnreadBadgeCount(findContactCard(container, 'VIP Group G')), 2);

    // 1. Misclassified inbound arrives on shared_main (id=4001)
    await act(async () => {
      emitWSEvent({
        type: 'message.new',
        payload: {
          contact_id: 2,
          is_group: true,
          channel_id: CHANNEL_QR.id,
          channel_name: CHANNEL_QR.name,
          channel_type: 'personal_qr',
          share_mode: 'shared_main',
          last_msg_preview: 'SalesPhone: Self group reply',
          last_msg_at: '14:02',
          last_msg_sent_at: isoAt(110),
          message: {
            id: 4001,
            contact_id: 2,
            channel_id: CHANNEL_QR.id,
            channel_name: CHANNEL_QR.name,
            channel_type: 'personal_qr',
            share_mode: 'shared_main',
            direction: 'in',
            source: 'customer',
            msg_type: 'text',
            content: 'Self group reply',
            sent_at: isoAt(110),
            ack_status: 'read',
          },
        },
      });
    });
    await flushReact(4);
    assert.equal(getContactUnreadBadgeCount(findContactCard(container, 'VIP Group G')), 3);
    assert.ok(container.textContent.includes('通过「QR Main 11」沟通'));
    assert.ok(container.textContent.includes('Preloaded mobile outbound'));
    // Preloaded id=3998 must keep 手机App同步 and Private QR 12, while id=4001 is not yet upgraded.
    // Replay stale inbound for preloaded id=3998 -> must stay out/mobile_app, unread stays 3, no /read
    await act(async () => {
      emitWSEvent({
        type: 'message.new',
        payload: {
          contact_id: 2,
          is_group: true,
          channel_id: CHANNEL_QR.id,
          channel_name: CHANNEL_QR.name,
          channel_type: 'personal_qr',
          share_mode: 'shared_main',
          last_msg_preview: 'SalesPhone: Preloaded mobile outbound',
          last_msg_sent_at: isoAt(95),
          message: {
            id: 3998,
            contact_id: 2,
            channel_id: CHANNEL_QR.id,
            channel_name: CHANNEL_QR.name,
            channel_type: 'personal_qr',
            share_mode: 'shared_main',
            direction: 'in',
            source: 'customer',
            msg_type: 'text',
            content: 'Preloaded mobile outbound',
            sent_at: isoAt(95),
            ack_status: 'read',
          },
        },
      });
    });
    await flushReact(4);
    assert.equal(getContactUnreadBadgeCount(findContactCard(container, 'VIP Group G')), 3);
    assert.ok(
      container.textContent.includes('手机App同步'),
      'Preloaded GET /timeline out/mobile_app message must retain 手机App同步 on stale inbound replay'
    );
    assert.ok(
      container.textContent.includes('通过「Private QR 12」沟通'),
      'Preloaded GET /timeline out/mobile_app message must retain Private QR 12 divider on stale inbound replay'
    );

    // 2. Genuine in -> out/mobile_app upgrade arrives on bound_private (id=4001)
    await act(async () => {
      emitWSEvent({
        type: 'message.new',
        payload: {
          contact_id: 2,
          is_group: true,
          channel_id: CHANNEL_PRIVATE.id,
          channel_name: CHANNEL_PRIVATE.name,
          channel_type: 'personal_qr',
          share_mode: 'bound_private',
          last_msg_preview: 'Self group reply',
          last_msg_at: '14:02',
          last_msg_sent_at: isoAt(110),
          reclassified_from_inbound: true,
          unread_delta: -1,
          message: {
            id: 4001,
            contact_id: 2,
            channel_id: CHANNEL_PRIVATE.id,
            channel_name: CHANNEL_PRIVATE.name,
            channel_type: 'personal_qr',
            share_mode: 'bound_private',
            direction: 'out',
            source: 'mobile_app',
            msg_type: 'text',
            content: 'Self group reply',
            sent_at: isoAt(110),
            ack_status: 'sent',
          },
        },
      });
    });
    await flushReact(4);
    assert.equal(getContactUnreadBadgeCount(findContactCard(container, 'VIP Group G')), 2);
    assert.ok(container.textContent.includes('手机App同步'), 'Timeline must show mobile_app badge');
    assert.ok(container.textContent.includes('通过「Private QR 12」沟通'), 'Timeline divider must show Private QR 12');

    // 3. Replay duplicate out/mobile_app (even without channel_name) AND stale inbound frame (same id=4001, same sent_at)
    await act(async () => {
      emitWSEvent({
        type: 'message.new',
        payload: {
          contact_id: 2,
          is_group: true,
          channel_id: CHANNEL_PRIVATE.id,
          channel_type: 'personal_qr',
          share_mode: 'bound_private',
          last_msg_preview: 'Self group reply',
          last_msg_sent_at: isoAt(110),
          reclassified_from_inbound: true,
          unread_delta: -1,
          message: {
            id: 4001,
            contact_id: 2,
            channel_id: CHANNEL_PRIVATE.id,
            direction: 'out',
            source: 'mobile_app',
            msg_type: 'text',
            content: 'Self group reply',
            sent_at: isoAt(110),
            ack_status: 'sent',
          },
        },
      });
      emitWSEvent({
        type: 'message.new',
        payload: {
          contact_id: 2,
          is_group: true,
          channel_id: CHANNEL_QR.id,
          channel_name: CHANNEL_QR.name,
          channel_type: 'personal_qr',
          share_mode: 'shared_main',
          last_msg_preview: 'SalesPhone: Self group reply',
          last_msg_at: '14:02',
          last_msg_sent_at: isoAt(110),
          message: {
            id: 4001,
            contact_id: 2,
            channel_id: CHANNEL_QR.id,
            channel_name: CHANNEL_QR.name,
            channel_type: 'personal_qr',
            share_mode: 'shared_main',
            direction: 'in',
            source: 'customer',
            msg_type: 'text',
            content: 'Self group reply',
            sent_at: isoAt(110),
            ack_status: 'read',
          },
        },
      });
    });
    await flushReact(4);

    assert.ok(
      container.textContent.includes('手机App同步'),
      'Selected timeline must retain 手机App同步 after stale inbound replay'
    );
    assert.ok(
      container.textContent.includes('通过「Private QR 12」沟通'),
      'Selected timeline must retain Private QR 12 channel divider after stale inbound replay'
    );
    let cardG = findContactCard(container, 'VIP Group G');
    assert.equal(getContactUnreadBadgeCount(cardG), 2, 'Other 2 unreads must remain preserved');
    assert.ok(cardG.textContent.includes('✓✓') && !cardG.textContent.includes('[待回]'));
    assert.ok(
      cardG.textContent.includes('Self group reply') &&
        !cardG.textContent.includes('SalesPhone: Self group reply')
    );
    assert.equal(
      findElements(
        cardG,
        (el) => el.tagName === 'SPAN' && el.getAttribute('title') === '个人扫码私号进线'
      ).length,
      1
    );
    assert.equal(
      findElements(
        cardG,
        (el) => el.tagName === 'SPAN' && el.getAttribute('title') === '团队扫码主号进线'
      ).length,
      0
    );
    assert.equal(
      requests.filter((r) => r.url === '/api/v1/contacts/2/read' && r.method === 'POST').length,
      0,
      'Auto-peeked contact must not POST /read'
    );

    // Sub-scenario B: Actively open Group G -> stale inbound replay must not regress timeline, POST /read, or WABA window
    await act(async () => {
      findContactCard(container, 'VIP Group G').click();
    });
    await flushReact(6);
    assert.equal(getContactUnreadBadgeCount(findContactCard(container, 'VIP Group G')), 0);
    assert.ok(container.textContent.includes('API 24h 免费窗口已超时'));

    await act(async () => {
      emitWSEvent({
        type: 'message.new',
        payload: {
          contact_id: 2,
          is_group: true,
          channel_id: CHANNEL_QR.id,
          channel_name: CHANNEL_QR.name,
          channel_type: 'personal_qr',
          share_mode: 'shared_main',
          last_msg_preview: 'SalesPhone: Active open reply',
          last_msg_sent_at: isoAt(140),
          message: {
            id: 5001,
            contact_id: 2,
            channel_id: CHANNEL_QR.id,
            channel_name: CHANNEL_QR.name,
            channel_type: 'personal_qr',
            share_mode: 'shared_main',
            direction: 'in',
            source: 'customer',
            msg_type: 'text',
            content: 'Active open reply',
            sent_at: isoAt(140),
            ack_status: 'read',
          },
        },
      });
    });
    await flushReact(4);

    await act(async () => {
      emitWSEvent({
        type: 'message.new',
        payload: {
          contact_id: 2,
          is_group: true,
          channel_id: CHANNEL_PRIVATE.id,
          channel_name: CHANNEL_PRIVATE.name,
          channel_type: 'personal_qr',
          share_mode: 'bound_private',
          last_msg_preview: 'Active open reply',
          last_msg_sent_at: isoAt(140),
          reclassified_from_inbound: true,
          unread_delta: 0,
          message: {
            id: 5001,
            contact_id: 2,
            channel_id: CHANNEL_PRIVATE.id,
            channel_name: CHANNEL_PRIVATE.name,
            channel_type: 'personal_qr',
            share_mode: 'bound_private',
            direction: 'out',
            source: 'mobile_app',
            msg_type: 'text',
            content: 'Active open reply',
            sent_at: isoAt(140),
            ack_status: 'sent',
          },
        },
      });
    });
    await flushReact(4);

    assert.ok(container.textContent.includes('手机App同步'));
    assert.ok(container.textContent.includes('通过「Private QR 12」沟通'));

    const readCountBeforeStaleReplay = requests.filter(
      (r) => r.url === '/api/v1/contacts/2/read' && r.method === 'POST'
    ).length;

    await act(async () => {
      emitWSEvent({
        type: 'message.new',
        payload: {
          contact_id: 2,
          is_group: true,
          channel_id: CHANNEL_WABA.id,
          channel_name: CHANNEL_WABA.name,
          channel_type: 'waba_api',
          share_mode: 'shared_main',
          last_msg_preview: 'SalesPhone: Active open reply',
          last_msg_sent_at: isoAt(140),
          message: {
            id: 5001,
            contact_id: 2,
            channel_id: CHANNEL_WABA.id,
            channel_name: CHANNEL_WABA.name,
            channel_type: 'waba_api',
            share_mode: 'shared_main',
            direction: 'in',
            source: 'customer',
            msg_type: 'text',
            content: 'Active open reply',
            sent_at: isoAt(140),
            ack_status: 'read',
          },
        },
      });
    });
    await flushReact(4);

    assert.ok(
      container.textContent.includes('手机App同步'),
      'Actively open timeline must retain 手机App同步 on stale inbound replay'
    );
    assert.ok(
      container.textContent.includes('通过「Private QR 12」沟通'),
      'Actively open timeline must retain Private QR 12 channel divider'
    );
    assert.ok(
      !container.textContent.includes('通过「WABA 13」沟通'),
      'Stale inbound replay must not switch timeline message channel divider to WABA 13'
    );
    cardG = findContactCard(container, 'VIP Group G');
    assert.ok(cardG.textContent.includes('✓✓') && !cardG.textContent.includes('[待回]'));
    assert.equal(
      findElements(
        cardG,
        (el) => el.tagName === 'SPAN' && el.getAttribute('title') === '个人扫码私号进线'
      ).length,
      1
    );
    assert.equal(
      requests.filter((r) => r.url === '/api/v1/contacts/2/read' && r.method === 'POST').length,
      readCountBeforeStaleReplay,
      'Stale inbound replay for already-corrected outbound ID must NOT fire POST /read'
    );
    assert.ok(
      container.textContent.includes('API 24h 免费窗口已超时'),
      'Stale inbound replay for already-corrected outbound ID must NOT mutate expired WABA window'
    );

    // Sub-scenario C: Switch to Contact A; Group G gets customer B (unread=1) then unread_delta=0 correction -> stays 1
    await act(async () => {
      findContactCard(container, 'Alice Client').click();
    });
    await flushReact(4);
    await act(async () => {
      emitWSEvent({
        type: 'message.new',
        payload: {
          contact_id: 2,
          is_group: true,
          channel_id: CHANNEL_QR.id,
          channel_type: 'personal_qr',
          share_mode: 'shared_main',
          last_msg_preview: 'Buyer B live',
          last_msg_sent_at: isoAt(160),
          message: {
            id: 5002,
            contact_id: 2,
            channel_id: CHANNEL_QR.id,
            direction: 'in',
            source: 'customer',
            msg_type: 'text',
            content: 'Buyer B live',
            sent_at: isoAt(160),
            ack_status: 'read',
          },
        },
      });
    });
    await flushReact(4);
    assert.equal(getContactUnreadBadgeCount(findContactCard(container, 'VIP Group G')), 1);

    await act(async () => {
      emitWSEvent({
        type: 'message.new',
        payload: {
          contact_id: 2,
          is_group: true,
          channel_id: CHANNEL_PRIVATE.id,
          channel_type: 'personal_qr',
          share_mode: 'bound_private',
          last_msg_preview: 'Buyer B live',
          last_msg_sent_at: isoAt(160),
          reclassified_from_inbound: true,
          unread_delta: 0,
          message: {
            id: 5003,
            contact_id: 2,
            channel_id: CHANNEL_PRIVATE.id,
            direction: 'out',
            source: 'mobile_app',
            msg_type: 'text',
            content: 'Earlier read self reply',
            sent_at: isoAt(155),
            ack_status: 'sent',
          },
        },
      });
    });
    await flushReact(4);
    cardG = findContactCard(container, 'VIP Group G');
    assert.equal(getContactUnreadBadgeCount(cardG), 1, 'unread_delta=0 correction must preserve customer B unread=1');
    assert.ok(cardG.textContent.includes('Buyer B live'));

    // Stale inbound replay for id=5003 after unread_delta=0 correction must keep unread=1 and Buyer B live
    await act(async () => {
      emitWSEvent({
        type: 'message.new',
        payload: {
          contact_id: 2,
          is_group: true,
          channel_id: CHANNEL_QR.id,
          channel_name: CHANNEL_QR.name,
          channel_type: 'personal_qr',
          share_mode: 'shared_main',
          last_msg_preview: 'SalesPhone: Earlier read self reply',
          last_msg_sent_at: isoAt(155),
          message: {
            id: 5003,
            contact_id: 2,
            channel_id: CHANNEL_QR.id,
            channel_name: CHANNEL_QR.name,
            channel_type: 'personal_qr',
            share_mode: 'shared_main',
            direction: 'in',
            source: 'customer',
            msg_type: 'text',
            content: 'Earlier read self reply',
            sent_at: isoAt(155),
            ack_status: 'read',
          },
        },
      });
    });
    await flushReact(4);
    cardG = findContactCard(container, 'VIP Group G');
    assert.equal(getContactUnreadBadgeCount(cardG), 1);
    assert.ok(cardG.textContent.includes('Buyer B live'));

    console.log('[PASS] testGroupSelectedTimelineAndCardRetainMobileOutboundOnStaleInboundReplay');
  } finally {
    await unmount();
  }
}

async function testGroupTimelineGetVsWsCorrectionBothOrdersAndIsolation() {
  const baseMs = Date.UTC(2026, 3, 1, 15, 0, 0);
  const isoAt = (secOffset: number) => new Date(baseMs + secOffset * 1000).toISOString();

  const CHANNEL_PRIVATE = {
    id: 12,
    name: 'Private QR 12',
    phone: '+86138000012',
    channel_type: 'personal_qr',
    share_mode: 'bound_private',
    status: 'connected',
  };

  // Part 1 & 2: Order 1 (delayed GET /timeline vs WS correction + message.ack) + authoritative delete + switch isolation + 403
  {
    const groupInitial = {
      ...CONTACT_B,
      id: 2,
      display_name: 'VIP Group G',
      is_group: true,
      member_count: 4,
      unread_count: 1,
      ai_takeover: true,
      last_msg_preview: 'SalesPhone: Self group reply',
      last_msg_direction: 'in',
      last_msg_at: '15:01',
      last_msg_sent_at: isoAt(60),
      last_channel_mode: 'shared_main',
      last_channel_type: 'personal_qr',
      has_shared_main: true,
      has_private_channel: false,
    };
    const contactA = {
      ...CONTACT_A,
      unread_count: 0,
      last_msg_preview: 'ALICE_HISTORY_MSG',
      last_msg_direction: 'in',
      last_msg_at: '15:00',
      last_msg_sent_at: isoAt(10),
    };

    const msg4001OldIn = {
      id: 4001,
      contact_id: 2,
      channel_id: CHANNEL_QR.id,
      channel_name: CHANNEL_QR.name,
      channel_type: 'personal_qr',
      share_mode: 'shared_main',
      wa_msg_id: 'WA-4001',
      direction: 'in',
      source: 'customer',
      participant_name: 'SalesPhone',
      msg_type: 'text',
      content: 'Self group reply',
      sent_at: isoAt(60),
      ack_status: 'read',
    };

    let groupTimelineMode: 'initial' | 'deferred' | 'forbidden' = 'initial';
    let nextGroupTimelineDeferred: Deferred<Response> | null = null;
    let serverContacts = [contactA, { ...groupInitial }];

    installFetchMock(async (req) => {
      if (req.url.startsWith('/api/v1/contacts') && !req.url.includes('/contacts/')) {
        return makeJsonResponse({ contacts: serverContacts });
      }
      if (req.url.startsWith('/api/v1/contacts/1/timeline')) {
        return makeJsonResponse(makeTimelinePayload(contactA, { inferredLang: '__RAW__' }));
      }
      if (req.url.startsWith('/api/v1/contacts/2/timeline')) {
        if (groupTimelineMode === 'forbidden') {
          return makeJsonResponse({ error: '无权查看其他同事名下的客户会话' }, 403);
        }
        if (groupTimelineMode === 'deferred' && nextGroupTimelineDeferred) {
          const d = nextGroupTimelineDeferred;
          nextGroupTimelineDeferred = null;
          return d.promise;
        }
        return makeJsonResponse({
          ...makeTimelinePayload(groupInitial, {
            inferredLang: '__RAW__',
            messages: [{ ...msg4001OldIn }],
          }),
          has_private_channel: false,
          sendable_channels: [CHANNEL_QR],
          default_channel_id: CHANNEL_QR.id,
        });
      }
      const base = defaultStaticRoutes(req.url, 'direct');
      if (base) return base;
      return makeJsonResponse({});
    });

    seedStore({ profileDrawerOpen: false });
    const { container, unmount } = await mountComponent(<InboxThreeColumn />);
    try {
      // Open Group G actively
      await act(async () => {
        findContactCard(container, 'VIP Group G').click();
      });
      await flushReact(6);
      assert.ok(container.textContent.includes('Self group reply'));
      assert.ok(container.textContent.includes('通过「QR Main 11」沟通'));

      // Start delayed GET /timeline T1 BEFORE WS correction + message.ack arrive
      const t1Deferred = createDeferred<Response>();
      groupTimelineMode = 'deferred';
      nextGroupTimelineDeferred = t1Deferred;
      await act(async () => {
        useAppStore.setState((s) => ({ inboxSyncTick: s.inboxSyncTick + 1 }));
      });
      await flushReact(2);

      // While T1 is pending, WS upgrades id=4001 to out/mobile_app on Private QR 12 and ack_status -> delivered
      await act(async () => {
        emitWSEvent({
          type: 'message.new',
          payload: {
            contact_id: 2,
            is_group: true,
            channel_id: CHANNEL_PRIVATE.id,
            channel_name: CHANNEL_PRIVATE.name,
            channel_type: 'personal_qr',
            share_mode: 'bound_private',
            ai_takeover: false,
            last_msg_preview: 'Self group reply',
            last_msg_at: '15:01',
            last_msg_sent_at: isoAt(60),
            reclassified_from_inbound: true,
            unread_delta: 0,
            message: {
              id: 4001,
              contact_id: 2,
              channel_id: CHANNEL_PRIVATE.id,
              channel_name: CHANNEL_PRIVATE.name,
              channel_type: 'personal_qr',
              share_mode: 'bound_private',
              wa_msg_id: 'WA-4001',
              direction: 'out',
              source: 'mobile_app',
              msg_type: 'text',
              content: 'Self group reply',
              sent_at: isoAt(60),
              ack_status: 'sent',
            },
          },
        });
        emitWSEvent({
          type: 'message.ack',
          payload: {
            channel_id: CHANNEL_PRIVATE.id,
            wa_msg_ids: ['WA-4001'],
            message_ids: [4001],
            contact_ids: [2],
            ack_status: 'delivered',
          },
        });
      });
      await flushReact(4);

      assert.ok(container.textContent.includes('手机App同步'));
      assert.ok(container.textContent.includes('通过「Private QR 12」沟通'));
      assert.equal(
        findElements(container, (el) => el.tagName === 'SPAN' && el.getAttribute('title') === '已送达').length,
        1,
        'Expected delivered receipt icon before delayed T1 resolves'
      );
      let cardG = findContactCard(container, 'VIP Group G');
      assert.ok(cardG.textContent.includes('✓✓') && !cardG.textContent.includes('[待回]'));
      assert.equal(
        findElements(cardG, (el) => el.tagName === 'SPAN' && el.getAttribute('title') === '个人扫码私号进线').length,
        1
      );

      // Resolve stale T1 returning OLD in/customer/QR Main 11/read + stale ai_takeover=true
      t1Deferred.resolve(
        makeJsonResponse({
          ...makeTimelinePayload(
            { ...groupInitial, unread_count: 0 },
            { inferredLang: '__RAW__', messages: [{ ...msg4001OldIn }] }
          ),
          has_private_channel: false,
          sendable_channels: [CHANNEL_QR],
          default_channel_id: CHANNEL_QR.id,
        })
      );
      await flushReact(6);

      assert.ok(
        container.textContent.includes('手机App同步'),
        'Delayed GET /timeline must NOT revert WS mobile_app correction back to inbound'
      );
      assert.ok(
        container.textContent.includes('通过「Private QR 12」沟通'),
        'Delayed GET /timeline must NOT revert Private QR 12 channel divider to QR Main 11'
      );
      assert.ok(
        !container.textContent.includes('通过「QR Main 11」沟通'),
        'Delayed GET /timeline must NOT restore old QR Main 11 channel divider'
      );
      assert.equal(
        findElements(container, (el) => el.tagName === 'SPAN' && el.getAttribute('title') === '已送达').length,
        1,
        'Delayed GET /timeline must preserve WS delivered outbound receipt (not regress to inbound ack=read)'
      );
      cardG = findContactCard(container, 'VIP Group G');
      assert.ok(cardG.textContent.includes('✓✓') && !cardG.textContent.includes('[待回]'));
      assert.equal(
        findElements(cardG, (el) => el.tagName === 'SPAN' && el.getAttribute('title') === '个人扫码私号进线').length,
        1
      );

      // Authoritative later GET /timeline T2 started AFTER WS correction omits id=4001 -> must remove it
      const t2Deferred = createDeferred<Response>();
      nextGroupTimelineDeferred = t2Deferred;
      serverContacts = [
        contactA,
        {
          ...groupInitial,
          unread_count: 0,
          ai_takeover: false,
          last_msg_preview: '',
          last_msg_direction: 'out',
          last_channel_mode: 'bound_private',
          has_private_channel: true,
        },
      ];
      await act(async () => {
        useAppStore.setState((s) => ({ inboxSyncTick: s.inboxSyncTick + 1 }));
      });
      await flushReact(2);
      t2Deferred.resolve(
        makeJsonResponse({
          ...makeTimelinePayload(
            { ...groupInitial, unread_count: 0, ai_takeover: false },
            { inferredLang: '__RAW__', messages: [] }
          ),
          has_private_channel: true,
          sendable_channels: [CHANNEL_QR, CHANNEL_PRIVATE],
          default_channel_id: CHANNEL_PRIVATE.id,
        })
      );
      await flushReact(6);
      assert.ok(
        !container.textContent.includes('Self group reply') && !container.textContent.includes('手机App同步'),
        'Authoritative later GET /timeline omitting deleted/hidden message must remove it'
      );

      // Switch isolation: delayed Group G timeline + WS correction must NOT leak into Contact A after switching
      const t3Deferred = createDeferred<Response>();
      nextGroupTimelineDeferred = t3Deferred;
      await act(async () => {
        useAppStore.setState((s) => ({ inboxSyncTick: s.inboxSyncTick + 1 }));
      });
      await flushReact(2);
      await act(async () => {
        emitWSEvent({
          type: 'message.new',
          payload: {
            contact_id: 2,
            is_group: true,
            channel_id: CHANNEL_PRIVATE.id,
            channel_name: CHANNEL_PRIVATE.name,
            channel_type: 'personal_qr',
            share_mode: 'bound_private',
            last_msg_preview: 'GROUP_SWITCH_ISOLATION_MSG',
            last_msg_sent_at: isoAt(90),
            message: {
              id: 4010,
              contact_id: 2,
              channel_id: CHANNEL_PRIVATE.id,
              channel_name: CHANNEL_PRIVATE.name,
              channel_type: 'personal_qr',
              share_mode: 'bound_private',
              direction: 'out',
              source: 'mobile_app',
              msg_type: 'text',
              content: 'GROUP_SWITCH_ISOLATION_MSG',
              sent_at: isoAt(90),
              ack_status: 'sent',
            },
          },
        });
        findContactCard(container, 'Alice Client').click();
      });
      await flushReact(6);
      t3Deferred.resolve(
        makeJsonResponse(
          makeTimelinePayload(groupInitial, {
            inferredLang: '__RAW__',
            messages: [
              {
                id: 4011,
                contact_id: 2,
                channel_id: CHANNEL_QR.id,
                channel_name: CHANNEL_QR.name,
                channel_type: 'personal_qr',
                share_mode: 'shared_main',
                direction: 'in',
                source: 'customer',
                msg_type: 'text',
                content: 'LEAKED_STALE_GROUP_MSG',
                sent_at: isoAt(85),
                ack_status: 'read',
              },
            ],
          })
        )
      );
      await flushReact(6);
      const timelinePaneA = findElements(
        container,
        (el) => el.tagName === 'DIV' && el.className.includes('flex-1 overflow-y-auto px-5 py-5')
      )[0];
      assert.ok(timelinePaneA && timelinePaneA.textContent.includes('ALICE_HISTORY_MSG'));
      assert.ok(
        !timelinePaneA.textContent.includes('LEAKED_STALE_GROUP_MSG') &&
          !timelinePaneA.textContent.includes('GROUP_SWITCH_ISOLATION_MSG'),
        'Stale Group G timeline/WS must not leak onto Contact A timeline after switching'
      );

      // Permission revocation (403) when switching back to Group G must clear stale timeline
      groupTimelineMode = 'forbidden';
      await act(async () => {
        findContactCard(container, 'VIP Group G').click();
      });
      await flushReact(6);
      const timelinePanesAfter403 = findElements(
        container,
        (el) => el.tagName === 'DIV' && el.className.includes('flex-1 overflow-y-auto px-5 py-5')
      );
      assert.ok(
        timelinePanesAfter403.length === 0 ||
          (!timelinePanesAfter403[0].textContent.includes('ALICE_HISTORY_MSG') &&
            !timelinePanesAfter403[0].textContent.includes('GROUP_SWITCH_ISOLATION_MSG')),
        '403 on Group G timeline must clear rendered timeline and not retain stale messages'
      );
    } finally {
      await unmount();
    }
  }

  // Part 3: Reverse order (?peek=1 returns out/mobile_app BEFORE WS reclassified_from_inbound/unread_delta=-1) + reconcile convergence
  {
    let groupSummary = {
      ...CONTACT_B,
      id: 2,
      display_name: 'VIP Group G',
      is_group: true,
      member_count: 4,
      unread_count: 2,
      last_msg_preview: 'Customer: q2',
      last_msg_direction: 'in',
      last_msg_at: '15:00',
      last_msg_sent_at: isoAt(50),
      last_channel_mode: 'shared_main',
      last_channel_type: 'personal_qr',
      has_shared_main: true,
      has_private_channel: true,
    };
    const contactA = {
      ...CONTACT_A,
      unread_count: 1,
      last_msg_preview: 'A_UNREAD_1',
      last_msg_direction: 'in',
      last_msg_at: '14:59',
      last_msg_sent_at: isoAt(20),
    };

    let peekMessages: any[] = [
      {
        id: 5999,
        contact_id: 2,
        channel_id: CHANNEL_QR.id,
        channel_name: CHANNEL_QR.name,
        channel_type: 'personal_qr',
        share_mode: 'shared_main',
        direction: 'in',
        source: 'customer',
        msg_type: 'text',
        content: 'Customer: q2',
        sent_at: isoAt(50),
        ack_status: 'read',
      },
    ];
    let nextPeekDeferred: Deferred<Response> | null = null;
    let nextContactsDeferred: Deferred<Response> | null = null;

    installFetchMock(async (req) => {
      if (req.url.startsWith('/api/v1/contacts') && !req.url.includes('/contacts/')) {
        if (nextContactsDeferred) {
          const d = nextContactsDeferred;
          nextContactsDeferred = null;
          return d.promise;
        }
        return makeJsonResponse({ contacts: [{ ...groupSummary }, contactA] });
      }
      if (req.url.startsWith('/api/v1/contacts/2/timeline')) {
        if (nextPeekDeferred) {
          const d = nextPeekDeferred;
          nextPeekDeferred = null;
          return d.promise;
        }
        return makeJsonResponse({
          ...makeTimelinePayload(groupSummary, {
            inferredLang: '__RAW__',
            messages: peekMessages,
          }),
          has_private_channel: true,
          sendable_channels: [CHANNEL_QR, CHANNEL_PRIVATE],
          default_channel_id: CHANNEL_PRIVATE.id,
        });
      }
      if (req.url.startsWith('/api/v1/contacts/1/timeline')) {
        return makeJsonResponse(makeTimelinePayload(contactA, { inferredLang: '__RAW__' }));
      }
      const base = defaultStaticRoutes(req.url, 'direct');
      if (base) return base;
      return makeJsonResponse({});
    });

    seedStore({ profileDrawerOpen: false });
    const { container, unmount } = await mountComponent(<InboxThreeColumn />);
    try {
      assert.equal(getContactUnreadBadgeCount(findContactCard(container, 'VIP Group G')), 2);

      // Reverse A: WS inbound id=6001 arrives (unread=3) -> ?peek=1 sees out/mobile_app FIRST -> delayed WS correction arrives -> unread decrements strictly once to 2
      await act(async () => {
        emitWSEvent({
          type: 'message.new',
          payload: {
            contact_id: 2,
            is_group: true,
            channel_id: CHANNEL_QR.id,
            channel_name: CHANNEL_QR.name,
            channel_type: 'personal_qr',
            share_mode: 'shared_main',
            last_msg_preview: 'SalesPhone: Reverse reply',
            last_msg_at: '15:02',
            last_msg_sent_at: isoAt(120),
            message: {
              id: 6001,
              contact_id: 2,
              channel_id: CHANNEL_QR.id,
              channel_name: CHANNEL_QR.name,
              channel_type: 'personal_qr',
              share_mode: 'shared_main',
              direction: 'in',
              source: 'customer',
              msg_type: 'text',
              content: 'Reverse reply',
              sent_at: isoAt(120),
              ack_status: 'read',
            },
          },
        });
      });
      await flushReact(4);
      let cardG = findContactCard(container, 'VIP Group G');
      assert.equal(getContactUnreadBadgeCount(cardG), 3);
      assert.ok(cardG.textContent.includes('[待回]'));

      const msg6001Out = {
        id: 6001,
        contact_id: 2,
        channel_id: CHANNEL_PRIVATE.id,
        channel_name: CHANNEL_PRIVATE.name,
        channel_type: 'personal_qr',
        share_mode: 'bound_private',
        direction: 'out',
        source: 'mobile_app',
        msg_type: 'text',
        content: 'Reverse reply',
        sent_at: isoAt(120),
        ack_status: 'sent',
      };
      const peekADeferred = createDeferred<Response>();
      const contactsADeferred = createDeferred<Response>();
      nextPeekDeferred = peekADeferred;
      nextContactsDeferred = contactsADeferred;
      await act(async () => {
        useAppStore.setState((s) => ({ inboxSyncTick: s.inboxSyncTick + 1 }));
      });
      await flushReact(2);

      // Update server state for future reconcile GETs, resolve ?peek=1 with out/mobile_app FIRST, and resolve in-flight GET /contacts with stale pre-upgrade unread=3
      peekMessages = [...peekMessages, msg6001Out];
      groupSummary = {
        ...groupSummary,
        unread_count: 2,
        last_msg_preview: 'Reverse reply',
        last_msg_direction: 'out',
        last_msg_at: '15:02',
        last_msg_sent_at: isoAt(120),
        last_channel_mode: 'bound_private',
      };
      peekADeferred.resolve(
        makeJsonResponse({
          ...makeTimelinePayload(
            { ...groupSummary, unread_count: 3 },
            { inferredLang: '__RAW__', messages: peekMessages }
          ),
          has_private_channel: true,
          sendable_channels: [CHANNEL_QR, CHANNEL_PRIVATE],
          default_channel_id: CHANNEL_PRIVATE.id,
        })
      );
      contactsADeferred.resolve(
        makeJsonResponse({
          contacts: [
            {
              ...groupSummary,
              unread_count: 3,
              last_msg_preview: 'SalesPhone: Reverse reply',
              last_msg_direction: 'in',
              last_channel_mode: 'shared_main',
            },
            contactA,
          ],
        })
      );
      await flushReact(6);
      assert.ok(container.textContent.includes('手机App同步'));
      assert.ok(container.textContent.includes('通过「Private QR 12」沟通'));

      // Now delayed WS correction for 6001 arrives -> must apply unread_delta=-1 (3 -> 2), NOT early-exit!
      await act(async () => {
        emitWSEvent({
          type: 'message.new',
          payload: {
            contact_id: 2,
            is_group: true,
            channel_id: CHANNEL_PRIVATE.id,
            channel_name: CHANNEL_PRIVATE.name,
            channel_type: 'personal_qr',
            share_mode: 'bound_private',
            last_msg_preview: 'Reverse reply',
            last_msg_at: '15:02',
            last_msg_sent_at: isoAt(120),
            reclassified_from_inbound: true,
            unread_delta: -1,
            message: { ...msg6001Out },
          },
        });
      });
      await flushReact(4);
      cardG = findContactCard(container, 'VIP Group G');
      assert.equal(
        getContactUnreadBadgeCount(cardG),
        2,
        'Delayed WS correction after peek timeline saw out must still decrement unread from 3 to 2'
      );
      assert.ok(cardG.textContent.includes('✓✓') && !cardG.textContent.includes('[待回]'));
      assert.ok(cardG.textContent.includes('Reverse reply'));
      assert.equal(
        findElements(cardG, (el) => el.tagName === 'SPAN' && el.getAttribute('title') === '个人扫码私号进线').length,
        1
      );

      // Replay duplicate WS correction and stale inbound -> stays 2
      await act(async () => {
        emitWSEvent({
          type: 'message.new',
          payload: {
            contact_id: 2,
            is_group: true,
            channel_id: CHANNEL_PRIVATE.id,
            channel_name: CHANNEL_PRIVATE.name,
            channel_type: 'personal_qr',
            share_mode: 'bound_private',
            last_msg_preview: 'Reverse reply',
            last_msg_sent_at: isoAt(120),
            reclassified_from_inbound: true,
            unread_delta: -1,
            message: { ...msg6001Out },
          },
        });
        emitWSEvent({
          type: 'message.new',
          payload: {
            contact_id: 2,
            is_group: true,
            channel_id: CHANNEL_QR.id,
            channel_name: CHANNEL_QR.name,
            channel_type: 'personal_qr',
            share_mode: 'shared_main',
            last_msg_preview: 'SalesPhone: Reverse reply',
            last_msg_sent_at: isoAt(120),
            message: {
              id: 6001,
              contact_id: 2,
              channel_id: CHANNEL_QR.id,
              channel_name: CHANNEL_QR.name,
              channel_type: 'personal_qr',
              share_mode: 'shared_main',
              direction: 'in',
              source: 'customer',
              msg_type: 'text',
              content: 'Reverse reply',
              sent_at: isoAt(120),
              ack_status: 'read',
            },
          },
        });
      });
      await flushReact(4);
      assert.equal(getContactUnreadBadgeCount(findContactCard(container, 'VIP Group G')), 2);
      await waitMs(450);
      assert.equal(getContactUnreadBadgeCount(findContactCard(container, 'VIP Group G')), 2);

      // Reverse B: peek timeline shows out -> reconcile GET /contacts returns unread=2 FIRST -> delayed WS unread_delta=-1 must NOT double-decrement to 1
      await act(async () => {
        emitWSEvent({
          type: 'message.new',
          payload: {
            contact_id: 2,
            is_group: true,
            channel_id: CHANNEL_QR.id,
            channel_name: CHANNEL_QR.name,
            channel_type: 'personal_qr',
            share_mode: 'shared_main',
            last_msg_preview: 'SalesPhone: Reverse B reply',
            last_msg_at: '15:03',
            last_msg_sent_at: isoAt(130),
            message: {
              id: 6002,
              contact_id: 2,
              channel_id: CHANNEL_QR.id,
              channel_name: CHANNEL_QR.name,
              channel_type: 'personal_qr',
              share_mode: 'shared_main',
              direction: 'in',
              source: 'customer',
              msg_type: 'text',
              content: 'Reverse B reply',
              sent_at: isoAt(130),
              ack_status: 'read',
            },
          },
        });
      });
      await flushReact(4);
      assert.equal(getContactUnreadBadgeCount(findContactCard(container, 'VIP Group G')), 3);

      const msg6002Out = {
        id: 6002,
        contact_id: 2,
        channel_id: CHANNEL_PRIVATE.id,
        channel_name: CHANNEL_PRIVATE.name,
        channel_type: 'personal_qr',
        share_mode: 'bound_private',
        direction: 'out',
        source: 'mobile_app',
        msg_type: 'text',
        content: 'Reverse B reply',
        sent_at: isoAt(130),
        ack_status: 'sent',
      };
      peekMessages = [...peekMessages, msg6002Out];
      groupSummary = {
        ...groupSummary,
        unread_count: 2,
        last_msg_preview: 'Reverse B reply',
        last_msg_direction: 'out',
        last_msg_at: '15:03',
        last_msg_sent_at: isoAt(130),
        last_channel_mode: 'bound_private',
      };
      const peekBDeferred = createDeferred<Response>();
      const contactsBDeferred = createDeferred<Response>();
      nextPeekDeferred = peekBDeferred;
      nextContactsDeferred = contactsBDeferred;
      await act(async () => {
        useAppStore.setState((s) => ({ inboxSyncTick: s.inboxSyncTick + 1 }));
      });
      await flushReact(2);
      peekBDeferred.resolve(
        makeJsonResponse({
          ...makeTimelinePayload(groupSummary, { inferredLang: '__RAW__', messages: peekMessages }),
          has_private_channel: true,
          sendable_channels: [CHANNEL_QR, CHANNEL_PRIVATE],
          default_channel_id: CHANNEL_PRIVATE.id,
        })
      );
      contactsBDeferred.resolve(makeJsonResponse({ contacts: [{ ...groupSummary }, contactA] }));
      await flushReact(6);
      await waitMs(450);

      cardG = findContactCard(container, 'VIP Group G');
      assert.equal(getContactUnreadBadgeCount(cardG), 2);
      assert.ok(cardG.textContent.includes('✓✓') && !cardG.textContent.includes('[待回]'));

      // Delayed WS unread_delta=-1 arrives AFTER GET /contacts already converged -> MUST stay 2 (not 1)!
      await act(async () => {
        emitWSEvent({
          type: 'message.new',
          payload: {
            contact_id: 2,
            is_group: true,
            channel_id: CHANNEL_PRIVATE.id,
            channel_name: CHANNEL_PRIVATE.name,
            channel_type: 'personal_qr',
            share_mode: 'bound_private',
            last_msg_preview: 'Reverse B reply',
            last_msg_at: '15:03',
            last_msg_sent_at: isoAt(130),
            reclassified_from_inbound: true,
            unread_delta: -1,
            message: { ...msg6002Out },
          },
        });
      });
      await flushReact(4);
      assert.equal(
        getContactUnreadBadgeCount(findContactCard(container, 'VIP Group G')),
        2,
        'Delayed WS unread_delta=-1 after GET /contacts converged must NOT double-decrement unread below 2'
      );

      // Reverse C: pre-mount / prior GET /contacts already had unread=2, ?peek=1 sees unseen out id=6003, delayed WS unread_delta=-1 arrives -> reconcile GET /contacts converges back to 2
      const msg6003Out = {
        id: 6003,
        contact_id: 2,
        channel_id: CHANNEL_PRIVATE.id,
        channel_name: CHANNEL_PRIVATE.name,
        channel_type: 'personal_qr',
        share_mode: 'bound_private',
        direction: 'out',
        source: 'mobile_app',
        msg_type: 'text',
        content: 'Reverse C pre-upgraded reply',
        sent_at: isoAt(140),
        ack_status: 'sent',
      };
      peekMessages = [...peekMessages, msg6003Out];
      groupSummary = {
        ...groupSummary,
        unread_count: 2,
        last_msg_preview: 'Reverse C pre-upgraded reply',
        last_msg_direction: 'out',
        last_msg_at: '15:04',
        last_msg_sent_at: isoAt(140),
        last_channel_mode: 'bound_private',
      };
      await act(async () => {
        useAppStore.setState((s) => ({ inboxSyncTick: s.inboxSyncTick + 1 }));
      });
      await flushReact(6);
      await act(async () => {
        emitWSEvent({
          type: 'message.new',
          payload: {
            contact_id: 2,
            is_group: true,
            channel_id: CHANNEL_PRIVATE.id,
            channel_name: CHANNEL_PRIVATE.name,
            channel_type: 'personal_qr',
            share_mode: 'bound_private',
            last_msg_preview: 'Reverse C pre-upgraded reply',
            last_msg_at: '15:04',
            last_msg_sent_at: isoAt(140),
            reclassified_from_inbound: true,
            unread_delta: -1,
            message: { ...msg6003Out },
          },
        });
      });
      await flushReact(4);
      await waitMs(450);
      assert.equal(
        getContactUnreadBadgeCount(findContactCard(container, 'VIP Group G')),
        2,
        'Reconcile GET /contacts must converge unread back to authoritative 2 after unseen out + delayed WS'
      );

      console.log('[PASS] testGroupTimelineGetVsWsCorrectionBothOrdersAndIsolation');
    } finally {
      await unmount();
    }
  }
}

async function testAckDisambiguationAcrossChannelsAndGroupsAfterRefresh() {
  const baseMs = Date.UTC(2026, 3, 1, 16, 0, 0);
  const isoAt = (secOffset: number) => new Date(baseMs + secOffset * 1000).toISOString();

  const CHANNEL_11 = {
    id: 11,
    name: 'QR Ch 11',
    phone: '+86138000011',
    channel_type: 'personal_qr',
    share_mode: 'shared_main',
    status: 'connected',
  };
  const CHANNEL_12 = {
    id: 12,
    name: 'QR Ch 12',
    phone: '+86138000012',
    channel_type: 'personal_qr',
    share_mode: 'bound_private',
    status: 'connected',
  };

  const group1 = {
    ...CONTACT_A,
    id: 1,
    display_name: 'Ack Group One',
    is_group: true,
    member_count: 3,
    last_msg_preview: 'G1 out',
    last_msg_direction: 'out',
    last_msg_at: '16:00',
    last_msg_sent_at: isoAt(10),
    has_shared_main: true,
  };
  const group2 = {
    ...CONTACT_B,
    id: 2,
    display_name: 'Ack Group Two',
    is_group: true,
    member_count: 3,
    last_msg_preview: 'G2 out',
    last_msg_direction: 'out',
    last_msg_at: '16:00',
    last_msg_sent_at: isoAt(9),
    has_private_channel: true,
  };
  const group3 = {
    ...CONTACT_B,
    id: 3,
    display_name: 'Ack Group Three',
    is_group: true,
    member_count: 3,
    last_msg_preview: 'G3 out',
    last_msg_direction: 'out',
    last_msg_at: '16:00',
    last_msg_sent_at: isoAt(8),
    has_shared_main: true,
  };
  const dm1 = {
    ...CONTACT_A,
    id: 4,
    display_name: 'Ack DM Ch11',
    is_group: false,
    last_msg_preview: 'DM1 out',
    last_msg_direction: 'out',
    last_msg_at: '16:00',
    last_msg_sent_at: isoAt(7),
    has_shared_main: true,
  };
  const dm2 = {
    ...CONTACT_B,
    id: 5,
    display_name: 'Ack DM Ch12',
    is_group: false,
    last_msg_preview: 'DM2 out',
    last_msg_direction: 'out',
    last_msg_at: '16:00',
    last_msg_sent_at: isoAt(6),
    has_private_channel: true,
  };

  const makeOutMsg = (id: number, contactId: number, ch: any, waMsgId: string, content: string, offsetSec: number) => ({
    id,
    contact_id: contactId,
    channel_id: ch.id,
    channel_name: ch.name,
    channel_type: ch.channel_type,
    share_mode: ch.share_mode,
    wa_msg_id: waMsgId,
    direction: 'out',
    source: 'workbench',
    msg_type: 'text',
    content,
    sent_at: isoAt(offsetSec),
    ack_status: 'sent',
  });

  const timelineMessagesByContact: Record<number, any[]> = {
    1: [
      makeOutMsg(7001, 1, CHANNEL_11, 'DUP-WA-ACK', 'G1_STANDARD_MSG', 10),
      makeOutMsg(7011, 1, CHANNEL_11, 'LEGACY-DUP', 'G1_LEGACY_SCOPED_MSG', 11),
      makeOutMsg(7021, 1, CHANNEL_11, 'LEGACY-CH-ONLY', 'G1_LEGACY_CH_ONLY_MSG', 12),
      makeOutMsg(7031, 1, CHANNEL_11, 'LEGACY-BARE', 'G1_LEGACY_BARE_MSG', 13),
    ],
    2: [
      makeOutMsg(7002, 2, CHANNEL_12, 'DUP-WA-ACK', 'G2_STANDARD_MSG', 10),
      makeOutMsg(7012, 2, CHANNEL_12, 'LEGACY-DUP', 'G2_LEGACY_SCOPED_MSG', 11),
    ],
    3: [
      makeOutMsg(7003, 3, CHANNEL_11, 'DUP-WA-ACK', 'G3_STANDARD_MSG', 10),
      makeOutMsg(7013, 3, CHANNEL_11, 'LEGACY-DUP', 'G3_LEGACY_SCOPED_MSG', 11),
      makeOutMsg(7023, 3, CHANNEL_11, 'LEGACY-CH-ONLY', 'G3_LEGACY_CH_ONLY_MSG', 12),
    ],
    4: [makeOutMsg(7024, 4, CHANNEL_11, 'LEGACY-CH-ONLY', 'DM1_LEGACY_CH_ONLY_MSG', 12)],
    5: [makeOutMsg(7025, 5, CHANNEL_12, 'LEGACY-CH-ONLY', 'DM2_LEGACY_CH_ONLY_MSG', 12)],
  };

  const timelineFetchCountsByContact: Record<number, number> = {};

  installFetchMock(async (req) => {
    if (req.url.startsWith('/api/v1/contacts') && !req.url.includes('/contacts/')) {
      return makeJsonResponse({ contacts: [group1, group2, group3, dm1, dm2] });
    }
    const match = req.url.match(/^\/api\/v1\/contacts\/(\d+)\/timeline/);
    if (match) {
      const cid = Number(match[1]);
      timelineFetchCountsByContact[cid] = (timelineFetchCountsByContact[cid] || 0) + 1;
      const ct = [group1, group2, group3, dm1, dm2].find((c) => c.id === cid)!;
      const ch = cid === 2 || cid === 5 ? CHANNEL_12 : CHANNEL_11;
      return makeJsonResponse({
        ...makeTimelinePayload(ct, { inferredLang: '__RAW__', messages: timelineMessagesByContact[cid] }),
        sendable_channels: [ch],
        default_channel_id: ch.id,
        channel_windows: [{ channel_id: ch.id, channel_type: ch.channel_type, has_history: true, can_reach: true }],
      });
    }
    const base = defaultStaticRoutes(req.url, 'direct');
    if (base) return base;
    return makeJsonResponse({});
  });

  seedStore({ profileDrawerOpen: false });
  const { container, unmount } = await mountComponent(<InboxThreeColumn />);
  try {
    await act(async () => {
      findContactCard(container, 'Ack Group One').click();
    });
    await flushReact(6);

    // 1. Standard message.ack (with message_ids=[7001]) + legacy scoped + channel-only + bare ambiguous ACK
    await act(async () => {
      emitWSEvent({
        type: 'message.ack',
        payload: {
          channel_id: CHANNEL_11.id,
          contact_ids: [1],
          message_ids: [7001],
          wa_msg_ids: ['DUP-WA-ACK'],
          ack_status: 'read',
        },
      });
      emitWSEvent({
        type: 'message.ack',
        payload: {
          channel_id: CHANNEL_11.id,
          contact_ids: [1],
          wa_msg_ids: ['LEGACY-DUP'],
          ack_status: 'delivered',
        },
      });
      emitWSEvent({
        type: 'message.ack',
        payload: {
          channel_id: CHANNEL_11.id,
          wa_msg_ids: ['LEGACY-CH-ONLY'],
          ack_status: 'read',
        },
      });
      emitWSEvent({
        type: 'message.ack',
        payload: {
          wa_msg_ids: ['LEGACY-BARE'],
          ack_status: 'read',
        },
      });
    });
    await flushReact(4);

    // On Group 1: 7001 -> read (客户已读), 7011 -> delivered (已送达), 7021 & 7031 stay sent (已发出)
    assert.equal(
      findElements(container, (el) => el.tagName === 'SPAN' && el.getAttribute('title') === '客户已读').length,
      1,
      'Group 1 must have exactly 1 read ACK (7001); channel-only & bare legacy WA IDs must not match group 1'
    );
    assert.equal(
      findElements(container, (el) => el.tagName === 'SPAN' && el.getAttribute('title') === '已送达').length,
      1,
      'Group 1 must have 1 delivered ACK from legacy scoped (ch=11, ct=1) event'
    );
    assert.equal(
      findElements(container, (el) => el.tagName === 'SPAN' && el.getAttribute('title') === '已发出').length,
      2,
      'Group 1 remaining 2 messages must stay sent'
    );

    // 2. Switch to Group 2 (different channel 12, same WA IDs) and force component timeline refresh -> must stay sent!
    await act(async () => {
      findContactCard(container, 'Ack Group Two').click();
    });
    await flushReact(6);
    await act(async () => {
      useAppStore.setState((s) => ({ inboxSyncTick: s.inboxSyncTick + 1 }));
    });
    await flushReact(6);
    assert.equal(
      findElements(container, (el) => el.tagName === 'SPAN' && el.getAttribute('title') === '客户已读').length,
      0,
      'Different-channel ACK with same wa_msg_id must NOT leak to Group 2 after refresh'
    );
    assert.equal(
      findElements(container, (el) => el.tagName === 'SPAN' && el.getAttribute('title') === '已送达').length,
      0,
      'Different-channel legacy ACK must NOT leak to Group 2 after refresh'
    );
    assert.equal(
      findElements(container, (el) => el.tagName === 'SPAN' && el.getAttribute('title') === '已发出').length,
      2
    );

    // 3. Switch to Group 3 (same channel 11, different group, same WA IDs) and refresh -> must stay sent!
    await act(async () => {
      findContactCard(container, 'Ack Group Three').click();
    });
    await flushReact(6);
    await act(async () => {
      useAppStore.setState((s) => ({ inboxSyncTick: s.inboxSyncTick + 1 }));
    });
    await flushReact(6);
    assert.equal(
      findElements(container, (el) => el.tagName === 'SPAN' && el.getAttribute('title') === '客户已读').length,
      0,
      'Same-channel Group 3 must NOT receive Group 1 ACK after refresh'
    );
    assert.equal(
      findElements(container, (el) => el.tagName === 'SPAN' && el.getAttribute('title') === '已送达').length,
      0
    );
    assert.equal(
      findElements(container, (el) => el.tagName === 'SPAN' && el.getAttribute('title') === '已发出').length,
      3
    );

    // 4. Ambiguous legacy channel-only ACK (no message_ids / contact_id / is_group) must NOT guess DM 4 or pollute cache!
    await act(async () => {
      findContactCard(container, 'Ack DM Ch11').click();
    });
    await flushReact(6);
    assert.equal(
      findElements(container, (el) => el.tagName === 'SPAN' && el.getAttribute('title') === '客户已读').length,
      0,
      'Ambiguous legacy channel-only ACK (channel_id + wa_msg_ids only) must NOT guess DM 4 as read'
    );
    assert.equal(
      findElements(container, (el) => el.tagName === 'SPAN' && el.getAttribute('title') === '已发出').length,
      1,
      'DM on channel 11 must stay sent when legacy ACK lacks contact/is_group/message_ids'
    );
    await act(async () => {
      useAppStore.setState((s) => ({ inboxSyncTick: s.inboxSyncTick + 1 }));
    });
    await flushReact(6);
    assert.equal(
      findElements(container, (el) => el.tagName === 'SPAN' && el.getAttribute('title') === '客户已读').length,
      0,
      'DM on channel 11 must remain sent after manual refresh when server state is sent'
    );

    // 5. DM on channel 12 must also stay sent
    await act(async () => {
      findContactCard(container, 'Ack DM Ch12').click();
    });
    await flushReact(6);
    assert.equal(
      findElements(container, (el) => el.tagName === 'SPAN' && el.getAttribute('title') === '客户已读').length,
      0,
      'DM on channel 12 must NOT inherit channel 11 legacy ACK'
    );

    // 6a. Explicit single-chat + channel legacy ACK (no message_ids) still works and stays isolated
    await act(async () => {
      findContactCard(container, 'Ack DM Ch11').click();
    });
    await flushReact(6);
    await act(async () => {
      emitWSEvent({
        type: 'message.ack',
        payload: {
          channel_id: CHANNEL_11.id,
          contact_ids: [4],
          wa_msg_ids: ['LEGACY-CH-ONLY'],
          ack_status: 'delivered',
        },
      });
    });
    await flushReact(4);
    assert.equal(
      findElements(container, (el) => el.tagName === 'SPAN' && el.getAttribute('title') === '已送达').length,
      1,
      'Explicit single-chat+channel legacy ACK must update DM 4 to delivered'
    );
    await act(async () => {
      useAppStore.setState((s) => ({ inboxSyncTick: s.inboxSyncTick + 1 }));
    });
    await flushReact(6);
    assert.equal(
      findElements(container, (el) => el.tagName === 'SPAN' && el.getAttribute('title') === '已送达').length,
      1,
      'Explicit single-chat+channel legacy ACK on DM 4 must survive timeline refresh'
    );
    // Group 1, Group 3, and DM 5 must remain untouched ('sent' for LEGACY-CH-ONLY)
    await act(async () => {
      findContactCard(container, 'Ack Group One').click();
    });
    await flushReact(6);
    assert.equal(
      findElements(container, (el) => el.tagName === 'SPAN' && el.getAttribute('title') === '已发出').length,
      2,
      'Group 1 LEGACY-CH-ONLY & LEGACY-BARE must stay sent'
    );
    await act(async () => {
      findContactCard(container, 'Ack Group Three').click();
    });
    await flushReact(6);
    assert.equal(
      findElements(container, (el) => el.tagName === 'SPAN' && el.getAttribute('title') === '已发出').length,
      3,
      'Group 3 messages must stay sent'
    );
    await act(async () => {
      findContactCard(container, 'Ack DM Ch12').click();
    });
    await flushReact(6);
    assert.equal(
      findElements(container, (el) => el.tagName === 'SPAN' && el.getAttribute('title') === '已发出').length,
      1,
      'DM 5 must stay sent'
    );

    // 6b. Bounded on-demand authoritative timeline sync when server truly confirms DM 4 read
    await act(async () => {
      findContactCard(container, 'Ack DM Ch11').click();
    });
    await flushReact(6);
    timelineMessagesByContact[4][0] = { ...timelineMessagesByContact[4][0], ack_status: 'read' };
    const dm4FetchesBefore = timelineFetchCountsByContact[4] || 0;
    await act(async () => {
      for (let i = 0; i < 3; i++) {
        emitWSEvent({
          type: 'message.ack',
          payload: {
            channel_id: CHANNEL_11.id,
            wa_msg_ids: ['LEGACY-CH-ONLY'],
            ack_status: 'read',
          },
        });
      }
    });
    await waitMs(220);
    await flushReact(6);
    assert.equal(
      (timelineFetchCountsByContact[4] || 0) - dm4FetchesBefore,
      1,
      'Burst of ambiguous channel-only ACKs should trigger at most 1 bounded authoritative timeline sync'
    );
    assert.equal(
      findElements(container, (el) => el.tagName === 'SPAN' && el.getAttribute('title') === '客户已读').length,
      1,
      'DM 4 should reflect authoritative server read status via bounded sync'
    );
    // Must not pollute Group 1, Group 3, or DM 5
    await act(async () => {
      findContactCard(container, 'Ack Group Three').click();
    });
    await flushReact(6);
    assert.equal(
      findElements(container, (el) => el.tagName === 'SPAN' && el.getAttribute('title') === '已发出').length,
      3,
      'Bounded sync on DM 4 must not pollute Group 3'
    );

    // 6c. Scheduled legacy ACK sync cancels cleanly on contact switch
    const g3FetchesBefore = timelineFetchCountsByContact[3] || 0;
    await act(async () => {
      emitWSEvent({
        type: 'message.ack',
        payload: {
          channel_id: CHANNEL_11.id,
          wa_msg_ids: ['LEGACY-CH-ONLY'],
          ack_status: 'read',
        },
      });
      findContactCard(container, 'Ack DM Ch12').click();
    });
    await waitMs(220);
    await flushReact(6);
    assert.equal(
      timelineFetchCountsByContact[3] || 0,
      g3FetchesBefore,
      'Scheduled legacy ACK sync timer for Group 3 must be cancelled on switch'
    );

    console.log('[PASS] testAckDisambiguationAcrossChannelsAndGroupsAfterRefresh');
  } finally {
    await unmount();
  }
}

async function testInflightGetVsWsCorrectionWith25MessagesTtlAndReverseOrder() {
  const baseMs = Date.UTC(2026, 3, 1, 17, 0, 0);
  const isoAt = (secOffset: number) => new Date(baseMs + secOffset * 1000).toISOString();

  const CHANNEL_PRIVATE = {
    id: 12,
    name: 'Private QR 12',
    phone: '+86138000012',
    channel_type: 'personal_qr',
    share_mode: 'bound_private',
    status: 'connected',
  };

  // Part A: Deferred old GET + A outbound correction + 25 distinct WS messages (evicts A from 20-item cache)
  {
    const groupG = {
      ...CONTACT_B,
      id: 2,
      display_name: 'VIP Group G',
      is_group: true,
      member_count: 4,
      unread_count: 1,
      ai_takeover: true,
      last_msg_preview: 'SalesPhone: Msg A',
      last_msg_direction: 'in',
      last_msg_at: '17:00',
      last_msg_sent_at: isoAt(60),
      last_channel_mode: 'shared_main',
      last_channel_type: 'personal_qr',
      has_shared_main: true,
      has_private_channel: false,
    };
    const msg8000Deleted = {
      id: 8000,
      contact_id: 2,
      channel_id: CHANNEL_QR.id,
      channel_name: CHANNEL_QR.name,
      channel_type: 'personal_qr',
      share_mode: 'shared_main',
      direction: 'in',
      source: 'customer',
      msg_type: 'text',
      content: 'SERVER_DELETED_DURING_T1',
      sent_at: isoAt(30),
      ack_status: 'read',
    };
    const msg8001OldIn = {
      id: 8001,
      contact_id: 2,
      channel_id: CHANNEL_QR.id,
      channel_name: CHANNEL_QR.name,
      channel_type: 'personal_qr',
      share_mode: 'shared_main',
      wa_msg_id: 'WA-8001',
      direction: 'in',
      source: 'customer',
      msg_type: 'text',
      content: 'Msg A',
      sent_at: isoAt(60),
      ack_status: 'read',
    };

    const deferredQueue: Deferred<Response>[] = [];
    let timelineMode: 'initial' | 'queue' | 'authoritative_final' = 'initial';
    let finalMessages: any[] = [];

    installFetchMock(async (req) => {
      if (req.url.startsWith('/api/v1/contacts') && !req.url.includes('/contacts/')) {
        return makeJsonResponse({ contacts: [CONTACT_A, groupG] });
      }
      if (req.url.startsWith('/api/v1/contacts/2/timeline')) {
        if (timelineMode === 'initial') {
          return makeJsonResponse({
            ...makeTimelinePayload(groupG, { inferredLang: '__RAW__', messages: [msg8000Deleted, msg8001OldIn] }),
            has_private_channel: false,
            sendable_channels: [CHANNEL_QR],
            default_channel_id: CHANNEL_QR.id,
          });
        }
        if (timelineMode === 'queue') {
          const d = createDeferred<Response>();
          deferredQueue.push(d);
          return d.promise;
        }
        return makeJsonResponse({
          ...makeTimelinePayload(
            { ...groupG, unread_count: 0, ai_takeover: false, has_private_channel: true },
            { inferredLang: '__RAW__', messages: finalMessages }
          ),
          has_private_channel: true,
          sendable_channels: [CHANNEL_QR, CHANNEL_PRIVATE],
          default_channel_id: CHANNEL_PRIVATE.id,
        });
      }
      if (req.url.startsWith('/api/v1/contacts/1/timeline')) {
        return makeJsonResponse(makeTimelinePayload(CONTACT_A, { inferredLang: '__RAW__' }));
      }
      const base = defaultStaticRoutes(req.url, 'direct');
      if (base) return base;
      return makeJsonResponse({});
    });

    seedStore({ profileDrawerOpen: false });
    const { container, unmount } = await mountComponent(<InboxThreeColumn />);
    try {
      await act(async () => {
        findContactCard(container, 'VIP Group G').click();
      });
      await flushReact(6);
      assert.ok(container.textContent.includes('SERVER_DELETED_DURING_T1'));
      assert.ok(container.textContent.includes('通过「QR Main 11」沟通'));

      // Start Deferred old GET T1
      timelineMode = 'queue';
      await act(async () => {
        useAppStore.setState((s) => ({ inboxSyncTick: s.inboxSyncTick + 1 }));
      });
      await flushReact(2);
      assert.equal(deferredQueue.length, 1, 'Expected Deferred T1 request');

      // While T1 is pending: A outbound correction + ack + 25 distinct new WS messages (evicts A from 20-item cache!)
      const msg8001Corrected = {
        ...msg8001OldIn,
        channel_id: CHANNEL_PRIVATE.id,
        channel_name: CHANNEL_PRIVATE.name,
        share_mode: 'bound_private',
        direction: 'out',
        source: 'mobile_app',
        ack_status: 'sent',
      };
      const burstMsgs: any[] = [];
      for (let i = 1; i <= 25; i++) {
        const tag = `BURST_MSG_${String(i).padStart(2, '0')}`;
        burstMsgs.push({
          id: 8001 + i,
          contact_id: 2,
          channel_id: CHANNEL_PRIVATE.id,
          channel_name: CHANNEL_PRIVATE.name,
          channel_type: 'personal_qr',
          share_mode: 'bound_private',
          wa_msg_id: `WA-BURST-${i}`,
          direction: 'in',
          source: 'customer',
          msg_type: 'text',
          content: tag,
          sent_at: isoAt(60 + i),
          ack_status: 'read',
        });
      }

      await act(async () => {
        emitWSEvent({
          type: 'message.new',
          payload: {
            contact_id: 2,
            is_group: true,
            channel_id: CHANNEL_PRIVATE.id,
            channel_name: CHANNEL_PRIVATE.name,
            channel_type: 'personal_qr',
            share_mode: 'bound_private',
            ai_takeover: false,
            last_msg_preview: 'Msg A',
            last_msg_sent_at: isoAt(60),
            reclassified_from_inbound: true,
            unread_delta: 0,
            message: msg8001Corrected,
          },
        });
        emitWSEvent({
          type: 'message.ack',
          payload: {
            channel_id: CHANNEL_PRIVATE.id,
            wa_msg_ids: ['WA-8001'],
            message_ids: [8001],
            contact_ids: [2],
            ack_status: 'delivered',
          },
        });
        for (const bm of burstMsgs) {
          emitWSEvent({
            type: 'message.new',
            payload: {
              contact_id: 2,
              is_group: true,
              channel_id: CHANNEL_PRIVATE.id,
              channel_name: CHANNEL_PRIVATE.name,
              channel_type: 'personal_qr',
              share_mode: 'bound_private',
              last_msg_preview: bm.content,
              last_msg_sent_at: bm.sent_at,
              message: bm,
            },
          });
        }
      });
      await flushReact(4);
      assert.ok(container.textContent.includes('手机App同步'));
      assert.ok(container.textContent.includes('BURST_MSG_01'));
      assert.ok(container.textContent.includes('BURST_MSG_25'));

      // Resolve stale T1 returning OLD [8000, 8001(in, QR Main 11)] WITHOUT the 25 burst messages!
      deferredQueue[0].resolve(
        makeJsonResponse({
          ...makeTimelinePayload(
            { ...groupG, unread_count: 0 },
            { inferredLang: '__RAW__', messages: [msg8000Deleted, msg8001OldIn] }
          ),
          has_private_channel: false,
          sendable_channels: [CHANNEL_QR],
          default_channel_id: CHANNEL_QR.id,
        })
      );
      await flushReact(6);

      // Immediately after T1 resolves (BEFORE follow-up reconcile completes):
      // 1) A must NOT briefly revert to 'in' / QR Main 11
      // 2) ALL 25 burst messages (including 01..05 evicted from 20-item cache!) must remain visible
      assert.ok(
        container.textContent.includes('手机App同步'),
        'Stale T1 after 25 WS messages must NOT revert A back to inbound'
      );
      const t1Text = container.textContent;
      const idxDeleted8000 = t1Text.indexOf('SERVER_DELETED_DURING_T1');
      const idxPrivDivider = t1Text.indexOf('通过「Private QR 12」沟通');
      const idxMsgA = t1Text.indexOf('Msg A');
      assert.ok(
        idxPrivDivider !== -1 && idxMsgA !== -1 && idxPrivDivider < idxMsgA &&
          !t1Text.slice(Math.max(0, idxDeleted8000), idxMsgA).includes('通过「QR Main 11」沟通'),
        'Stale T1 after 25 WS messages must keep Msg A under Private QR 12 divider (not revert to QR Main 11)'
      );
      assert.equal(
        findElements(container, (el) => el.tagName === 'SPAN' && el.getAttribute('title') === '已送达').length,
        1,
        'Stale T1 after 25 WS messages must preserve A delivered ACK'
      );
      for (let i = 1; i <= 25; i++) {
        const tag = `BURST_MSG_${String(i).padStart(2, '0')}`;
        assert.ok(
          container.textContent.includes(tag),
          `Stale T1 must NOT wipe ${tag} after 25-message cache eviction`
        );
      }

      // Resolve automatic follow-up authoritative reconcile GET (omitting server-deleted 8000)
      assert.ok(deferredQueue.length >= 2, 'Expected automatic follow-up authoritative reconcile GET after stale T1');
      const authoritativeAfterBurst = [{ ...msg8001Corrected, ack_status: 'delivered' }, ...burstMsgs];
      deferredQueue[1].resolve(
        makeJsonResponse({
          ...makeTimelinePayload(
            { ...groupG, unread_count: 0, ai_takeover: false, has_private_channel: true },
            { inferredLang: '__RAW__', messages: authoritativeAfterBurst }
          ),
          has_private_channel: true,
          sendable_channels: [CHANNEL_QR, CHANNEL_PRIVATE],
          default_channel_id: CHANNEL_PRIVATE.id,
        })
      );
      await flushReact(6);

      assert.ok(
        !container.textContent.includes('SERVER_DELETED_DURING_T1'),
        'Authoritative reconcile GET must remove server-deleted message 8000'
      );
      assert.ok(
        !container.textContent.includes('通过「QR Main 11」沟通'),
        'QR Main 11 divider must disappear once server-deleted 8000 is removed'
      );
      assert.ok(container.textContent.includes('手机App同步') && container.textContent.includes('BURST_MSG_01'));
      assert.ok(container.textContent.includes('BURST_MSG_25'));

      // Later authoritative GET omitting A and BURST_MSG_03 must still delete them cleanly
      timelineMode = 'authoritative_final';
      finalMessages = burstMsgs.filter((m) => m.id !== 8004);
      await act(async () => {
        useAppStore.setState((s) => ({ inboxSyncTick: s.inboxSyncTick + 1 }));
      });
      await flushReact(6);
      assert.ok(!container.textContent.includes('手机App同步'), 'Later authoritative GET omitting A must remove A');
      assert.ok(!container.textContent.includes('BURST_MSG_03'), 'Later authoritative GET omitting BURST_MSG_03 must remove it');
      assert.ok(container.textContent.includes('BURST_MSG_25'));
    } finally {
      await unmount();
    }
  }

  // Part B: TTL (> 60s) expiry during Deferred old GET
  {
    const realDateNow = Date.now;
    let fakeNow = baseMs;
    Date.now = () => fakeNow;

    const groupG = {
      ...CONTACT_B,
      id: 2,
      display_name: 'TTL Group G',
      is_group: true,
      member_count: 4,
      unread_count: 0,
      last_msg_preview: 'TTL msg A',
      last_msg_direction: 'in',
      last_msg_sent_at: isoAt(60),
      has_shared_main: true,
    };
    const msg8100Old = {
      id: 8100,
      contact_id: 2,
      channel_id: CHANNEL_QR.id,
      channel_name: CHANNEL_QR.name,
      channel_type: 'personal_qr',
      share_mode: 'shared_main',
      direction: 'in',
      source: 'customer',
      msg_type: 'text',
      content: 'TTL_REMOVED_ON_SERVER',
      sent_at: isoAt(30),
      ack_status: 'read',
    };
    const msg8101OldIn = {
      id: 8101,
      contact_id: 2,
      channel_id: CHANNEL_QR.id,
      channel_name: CHANNEL_QR.name,
      channel_type: 'personal_qr',
      share_mode: 'shared_main',
      wa_msg_id: 'WA-8101',
      direction: 'in',
      source: 'customer',
      msg_type: 'text',
      content: 'TTL msg A',
      sent_at: isoAt(60),
      ack_status: 'read',
    };
    const msg8101Corrected = {
      ...msg8101OldIn,
      channel_id: CHANNEL_PRIVATE.id,
      channel_name: CHANNEL_PRIVATE.name,
      share_mode: 'bound_private',
      direction: 'out',
      source: 'mobile_app',
      ack_status: 'sent',
    };
    const msg8102New = {
      id: 8102,
      contact_id: 2,
      channel_id: CHANNEL_PRIVATE.id,
      channel_name: CHANNEL_PRIVATE.name,
      channel_type: 'personal_qr',
      share_mode: 'bound_private',
      direction: 'in',
      source: 'customer',
      msg_type: 'text',
      content: 'TTL_NEW_MSG',
      sent_at: isoAt(65),
      ack_status: 'read',
    };

    const deferredQueue: Deferred<Response>[] = [];
    let mode: 'initial' | 'queue' | 'final_delete' = 'initial';

    installFetchMock(async (req) => {
      if (req.url.startsWith('/api/v1/contacts') && !req.url.includes('/contacts/')) {
        return makeJsonResponse({ contacts: [CONTACT_A, groupG] });
      }
      if (req.url.startsWith('/api/v1/contacts/2/timeline')) {
        if (mode === 'initial') {
          return makeJsonResponse({
            ...makeTimelinePayload(groupG, { inferredLang: '__RAW__', messages: [msg8100Old, msg8101OldIn] }),
            has_private_channel: false,
            sendable_channels: [CHANNEL_QR],
            default_channel_id: CHANNEL_QR.id,
          });
        }
        if (mode === 'queue') {
          const d = createDeferred<Response>();
          deferredQueue.push(d);
          return d.promise;
        }
        return makeJsonResponse({
          ...makeTimelinePayload(groupG, { inferredLang: '__RAW__', messages: [msg8102New] }),
          has_private_channel: true,
          sendable_channels: [CHANNEL_QR, CHANNEL_PRIVATE],
          default_channel_id: CHANNEL_PRIVATE.id,
        });
      }
      if (req.url.startsWith('/api/v1/contacts/1/timeline')) {
        return makeJsonResponse(makeTimelinePayload(CONTACT_A, { inferredLang: '__RAW__' }));
      }
      const base = defaultStaticRoutes(req.url, 'direct');
      if (base) return base;
      return makeJsonResponse({});
    });

    seedStore({ profileDrawerOpen: false });
    const { container, unmount } = await mountComponent(<InboxThreeColumn />);
    try {
      await act(async () => {
        findContactCard(container, 'TTL Group G').click();
      });
      await flushReact(6);

      mode = 'queue';
      await act(async () => {
        useAppStore.setState((s) => ({ inboxSyncTick: s.inboxSyncTick + 1 }));
      });
      await flushReact(2);

      fakeNow += 1000;
      await act(async () => {
        emitWSEvent({
          type: 'message.new',
          payload: {
            contact_id: 2,
            is_group: true,
            channel_id: CHANNEL_PRIVATE.id,
            channel_name: CHANNEL_PRIVATE.name,
            channel_type: 'personal_qr',
            share_mode: 'bound_private',
            last_msg_preview: 'TTL msg A',
            last_msg_sent_at: isoAt(60),
            reclassified_from_inbound: true,
            unread_delta: 0,
            message: msg8101Corrected,
          },
        });
        emitWSEvent({
          type: 'message.new',
          payload: {
            contact_id: 2,
            is_group: true,
            channel_id: CHANNEL_PRIVATE.id,
            channel_name: CHANNEL_PRIVATE.name,
            channel_type: 'personal_qr',
            share_mode: 'bound_private',
            last_msg_preview: 'TTL_NEW_MSG',
            last_msg_sent_at: isoAt(65),
            message: msg8102New,
          },
        });
      });
      await flushReact(4);

      // Advance clock past 60s TTL while T1 is still pending!
      fakeNow += 65_000;

      deferredQueue[0].resolve(
        makeJsonResponse({
          ...makeTimelinePayload(groupG, { inferredLang: '__RAW__', messages: [msg8100Old, msg8101OldIn] }),
          has_private_channel: false,
          sendable_channels: [CHANNEL_QR],
          default_channel_id: CHANNEL_QR.id,
        })
      );
      await flushReact(6);

      assert.ok(
        container.textContent.includes('手机App同步'),
        'Stale T1 past 60s TTL must NOT revert A back to inbound'
      );
      assert.ok(
        container.textContent.includes('TTL_NEW_MSG'),
        'Stale T1 past 60s TTL must NOT wipe newer WS message'
      );
      assert.ok(deferredQueue.length >= 2, 'Expected authoritative reconcile GET after TTL-expired stale T1');

      deferredQueue[1].resolve(
        makeJsonResponse({
          ...makeTimelinePayload(groupG, { inferredLang: '__RAW__', messages: [msg8101Corrected, msg8102New] }),
          has_private_channel: true,
          sendable_channels: [CHANNEL_QR, CHANNEL_PRIVATE],
          default_channel_id: CHANNEL_PRIVATE.id,
        })
      );
      await flushReact(6);
      assert.ok(!container.textContent.includes('TTL_REMOVED_ON_SERVER'));
      assert.ok(container.textContent.includes('手机App同步') && container.textContent.includes('TTL_NEW_MSG'));

      // Subsequent authoritative GET omitting 8101 deletes it
      mode = 'final_delete';
      await act(async () => {
        useAppStore.setState((s) => ({ inboxSyncTick: s.inboxSyncTick + 1 }));
      });
      await flushReact(6);
      assert.ok(!container.textContent.includes('手机App同步'), 'Later authoritative GET omitting 8101 must remove it');
      assert.ok(container.textContent.includes('TTL_NEW_MSG'));
    } finally {
      Date.now = realDateNow;
      await unmount();
    }
  }

  // Part C: Reverse order (?peek=1 returns out/mobile_app FIRST, while 25 new WS messages + TTL expire before delayed WS correction arrives)
  {
    const realDateNow = Date.now;
    let fakeNow = baseMs;
    Date.now = () => fakeNow;

    let groupSummary = {
      ...CONTACT_B,
      id: 2,
      display_name: 'Reverse Group G',
      is_group: true,
      member_count: 4,
      unread_count: 2,
      last_msg_preview: 'Customer: seed',
      last_msg_direction: 'in',
      last_msg_at: '17:00',
      last_msg_sent_at: isoAt(50),
      last_channel_mode: 'shared_main',
      last_channel_type: 'personal_qr',
      has_shared_main: true,
      has_private_channel: true,
    };
    const contactA = {
      ...CONTACT_A,
      unread_count: 1,
      last_msg_preview: 'A_UNREAD_1',
      last_msg_direction: 'in',
      last_msg_at: '16:59',
      last_msg_sent_at: isoAt(20),
    };
    const msg8201Out = {
      id: 8201,
      contact_id: 2,
      channel_id: CHANNEL_PRIVATE.id,
      channel_name: CHANNEL_PRIVATE.name,
      channel_type: 'personal_qr',
      share_mode: 'bound_private',
      direction: 'out',
      source: 'mobile_app',
      msg_type: 'text',
      content: 'Reverse Burst Reply',
      sent_at: isoAt(120),
      ack_status: 'sent',
    };
    const revBurstMsgs: any[] = [];
    for (let i = 1; i <= 25; i++) {
      revBurstMsgs.push({
        id: 8201 + i,
        contact_id: 2,
        channel_id: CHANNEL_PRIVATE.id,
        channel_name: CHANNEL_PRIVATE.name,
        channel_type: 'personal_qr',
        share_mode: 'bound_private',
        direction: 'out',
        source: 'mobile_app',
        msg_type: 'text',
        content: `REV_BURST_${String(i).padStart(2, '0')}`,
        sent_at: isoAt(120 + i),
        ack_status: 'sent',
      });
    }

    const peekQueue: Deferred<Response>[] = [];
    let mode: 'initial' | 'queue' | 'final_delete' = 'initial';
    let serverContacts = [{ ...groupSummary }, contactA];

    installFetchMock(async (req) => {
      if (req.url.startsWith('/api/v1/contacts') && !req.url.includes('/contacts/')) {
        return makeJsonResponse({ contacts: serverContacts });
      }
      if (req.url.startsWith('/api/v1/contacts/2/timeline')) {
        if (mode === 'initial') {
          return makeJsonResponse({
            ...makeTimelinePayload(groupSummary, { inferredLang: '__RAW__', messages: [] }),
            has_private_channel: true,
            sendable_channels: [CHANNEL_QR, CHANNEL_PRIVATE],
            default_channel_id: CHANNEL_PRIVATE.id,
          });
        }
        if (mode === 'queue') {
          const d = createDeferred<Response>();
          peekQueue.push(d);
          return d.promise;
        }
        return makeJsonResponse({
          ...makeTimelinePayload(groupSummary, { inferredLang: '__RAW__', messages: revBurstMsgs }),
          has_private_channel: true,
          sendable_channels: [CHANNEL_QR, CHANNEL_PRIVATE],
          default_channel_id: CHANNEL_PRIVATE.id,
        });
      }
      if (req.url.startsWith('/api/v1/contacts/1/timeline')) {
        return makeJsonResponse(makeTimelinePayload(contactA, { inferredLang: '__RAW__' }));
      }
      const base = defaultStaticRoutes(req.url, 'direct');
      if (base) return base;
      return makeJsonResponse({});
    });

    seedStore({ profileDrawerOpen: false });
    const { container, unmount } = await mountComponent(<InboxThreeColumn />);
    try {
      assert.equal(getContactUnreadBadgeCount(findContactCard(container, 'Reverse Group G')), 2);

      // WS inbound 8201 arrives -> unread=3
      await act(async () => {
        emitWSEvent({
          type: 'message.new',
          payload: {
            contact_id: 2,
            is_group: true,
            channel_id: CHANNEL_QR.id,
            channel_name: CHANNEL_QR.name,
            channel_type: 'personal_qr',
            share_mode: 'shared_main',
            last_msg_preview: 'SalesPhone: Reverse Burst Reply',
            last_msg_sent_at: isoAt(120),
            message: {
              id: 8201,
              contact_id: 2,
              channel_id: CHANNEL_QR.id,
              channel_name: CHANNEL_QR.name,
              channel_type: 'personal_qr',
              share_mode: 'shared_main',
              direction: 'in',
              source: 'customer',
              msg_type: 'text',
              content: 'Reverse Burst Reply',
              sent_at: isoAt(120),
              ack_status: 'read',
            },
          },
        });
      });
      await flushReact(4);
      assert.equal(getContactUnreadBadgeCount(findContactCard(container, 'Reverse Group G')), 3);

      // Start ?peek=1 GET T1 (server already has 8201 upgraded to out/mobile_app)
      mode = 'queue';
      await act(async () => {
        useAppStore.setState((s) => ({ inboxSyncTick: s.inboxSyncTick + 1 }));
      });
      await flushReact(2);

      // While T1 is pending: 25 WS messages arrive & clock exceeds TTL
      fakeNow += 1000;
      await act(async () => {
        for (const bm of revBurstMsgs) {
          emitWSEvent({
            type: 'message.new',
            payload: {
              contact_id: 2,
              is_group: true,
              channel_id: CHANNEL_PRIVATE.id,
              channel_name: CHANNEL_PRIVATE.name,
              channel_type: 'personal_qr',
              share_mode: 'bound_private',
              last_msg_preview: bm.content,
              last_msg_sent_at: bm.sent_at,
              message: bm,
            },
          });
        }
      });
      await flushReact(4);
      fakeNow += 65_000;

      // T1 resolves returning [8201(out)] WITHOUT revBurstMsgs -> 8201 shows out AND all 25 revBurstMsgs remain!
      peekQueue[0].resolve(
        makeJsonResponse({
          ...makeTimelinePayload({ ...groupSummary, unread_count: 3 }, { inferredLang: '__RAW__', messages: [msg8201Out] }),
          has_private_channel: true,
          sendable_channels: [CHANNEL_QR, CHANNEL_PRIVATE],
          default_channel_id: CHANNEL_PRIVATE.id,
        })
      );
      await flushReact(6);

      assert.ok(container.textContent.includes('手机App同步'), 'Reverse T1 must upgrade 8201 to out/mobile_app');
      for (let i = 1; i <= 25; i++) {
        assert.ok(
          container.textContent.includes(`REV_BURST_${String(i).padStart(2, '0')}`),
          `Reverse T1 must preserve REV_BURST_${String(i).padStart(2, '0')}`
        );
      }

      // Resolve authoritative reconcile GET
      assert.ok(peekQueue.length >= 2, 'Expected reconcile GET after reverse stale T1');
      groupSummary = { ...groupSummary, unread_count: 2 };
      serverContacts = [{ ...groupSummary }, contactA];
      peekQueue[1].resolve(
        makeJsonResponse({
          ...makeTimelinePayload(groupSummary, { inferredLang: '__RAW__', messages: [msg8201Out, ...revBurstMsgs] }),
          has_private_channel: true,
          sendable_channels: [CHANNEL_QR, CHANNEL_PRIVATE],
          default_channel_id: CHANNEL_PRIVATE.id,
        })
      );
      await flushReact(6);

      // Delayed WS correction arrives AFTER ?peek=1 already upgraded 8201 -> unread decrements once (3 -> 2)
      await act(async () => {
        emitWSEvent({
          type: 'message.new',
          payload: {
            contact_id: 2,
            is_group: true,
            channel_id: CHANNEL_PRIVATE.id,
            channel_name: CHANNEL_PRIVATE.name,
            channel_type: 'personal_qr',
            share_mode: 'bound_private',
            last_msg_preview: 'Reverse Burst Reply',
            last_msg_sent_at: isoAt(120),
            reclassified_from_inbound: true,
            unread_delta: -1,
            message: msg8201Out,
          },
        });
      });
      await flushReact(4);
      await waitMs(450);
      assert.equal(getContactUnreadBadgeCount(findContactCard(container, 'Reverse Group G')), 2);

      // Later authoritative GET omitting 8201 removes it cleanly
      mode = 'final_delete';
      await act(async () => {
        useAppStore.setState((s) => ({ inboxSyncTick: s.inboxSyncTick + 1 }));
      });
      await flushReact(6);
      assert.ok(!container.textContent.includes('Reverse Burst Reply'), 'Authoritative GET omitting 8201 must delete it');
      assert.ok(container.textContent.includes('REV_BURST_25'));
    } finally {
      Date.now = realDateNow;
      await unmount();
    }
  }

  console.log('[PASS] testInflightGetVsWsCorrectionWith25MessagesTtlAndReverseOrder');
}

async function testConsecutiveTimelineConflictsQuietAuthoritativeConvergenceAndLifecycleCleanup() {
  const baseMs = Date.UTC(2026, 3, 1, 18, 0, 0);
  const isoAt = (secOffset: number) => new Date(baseMs + secOffset * 1000).toISOString();

  const CHANNEL_PRIVATE = {
    id: 12,
    name: 'Private QR 12',
    phone: '+86138000012',
    channel_type: 'personal_qr',
    share_mode: 'bound_private',
    status: 'connected',
  };

  const makeMsg = (
    id: number,
    channel: any,
    dir: 'in' | 'out',
    source: string,
    content: string,
    offsetSec: number,
    ack: 'sent' | 'delivered' | 'read' = dir === 'in' ? 'read' : 'sent',
    waMsgId?: string
  ) => ({
    id,
    contact_id: 2,
    channel_id: channel.id,
    channel_name: channel.name,
    channel_type: 'personal_qr',
    share_mode: channel.share_mode,
    wa_msg_id: waMsgId || `WA-C3-${id}`,
    direction: dir,
    source,
    msg_type: 'text',
    content,
    sent_at: isoAt(offsetSec),
    ack_status: ack,
  });

  const makeBurst = (prefix: string, idBase: number, startSec: number) => {
    const out: any[] = [];
    for (let i = 1; i <= 25; i++) {
      out.push(
        makeMsg(
          idBase + i,
          CHANNEL_PRIVATE,
          'in',
          'customer',
          `${prefix}_${String(i).padStart(2, '0')}`,
          startSec + i,
          'read'
        )
      );
    }
    return out;
  };

  const emitBurst = (items: any[]) => {
    for (const m of items) {
      emitWSEvent({
        type: 'message.new',
        payload: {
          contact_id: 2,
          is_group: true,
          channel_id: CHANNEL_PRIVATE.id,
          channel_name: CHANNEL_PRIVATE.name,
          channel_type: 'personal_qr',
          share_mode: 'bound_private',
          last_msg_preview: m.content,
          last_msg_sent_at: m.sent_at,
          message: m,
        },
      });
    }
  };

  // Part 1: Three consecutive cache-eviction conflicts followed by complete quiet -> automatic convergence, no polling
  {
    const groupG = {
      ...CONTACT_B,
      id: 2,
      display_name: 'Conflict3 Group G',
      is_group: true,
      member_count: 4,
      unread_count: 0,
      last_msg_preview: 'CONFLICT3_MSG_A',
      last_msg_direction: 'in',
      last_msg_at: '18:00',
      last_msg_sent_at: isoAt(30),
      has_shared_main: true,
      has_private_channel: false,
    };
    const msg9000DeletedA = makeMsg(9000, CHANNEL_QR, 'in', 'customer', 'CONFLICT3_SERVER_DELETED_A', 10);
    const msg9001DeletedB = makeMsg(9001, CHANNEL_QR, 'in', 'customer', 'CONFLICT3_SERVER_DELETED_B', 20);
    const msg9002OldIn = makeMsg(9002, CHANNEL_QR, 'in', 'customer', 'CONFLICT3_MSG_A', 30, 'read', 'WA-9002');
    const msg9002Corrected = {
      ...msg9002OldIn,
      channel_id: CHANNEL_PRIVATE.id,
      channel_name: CHANNEL_PRIVATE.name,
      share_mode: 'bound_private',
      direction: 'out',
      source: 'mobile_app',
      ack_status: 'sent',
    };
    const msg9002CorrectedDelivered = { ...msg9002Corrected, ack_status: 'delivered' };

    const burst1 = makeBurst('B1', 9100, 100);
    const burst2 = makeBurst('B2', 9200, 200);
    const burst3 = makeBurst('B3', 9300, 300);

    const deferredQueue: Deferred<Response>[] = [];
    let mode: 'initial' | 'queue' = 'initial';

    installFetchMock(async (req) => {
      if (req.url.startsWith('/api/v1/contacts') && !req.url.includes('/contacts/')) {
        return makeJsonResponse({ contacts: [CONTACT_A, groupG] });
      }
      if (req.url.startsWith('/api/v1/contacts/2/timeline')) {
        if (mode === 'initial') {
          return makeJsonResponse({
            ...makeTimelinePayload(groupG, {
              inferredLang: '__RAW__',
              messages: [msg9000DeletedA, msg9001DeletedB, msg9002OldIn],
            }),
            has_private_channel: false,
            sendable_channels: [CHANNEL_QR],
            default_channel_id: CHANNEL_QR.id,
          });
        }
        const d = createDeferred<Response>();
        deferredQueue.push(d);
        return d.promise;
      }
      if (req.url.startsWith('/api/v1/contacts/1/timeline')) {
        return makeJsonResponse(makeTimelinePayload(CONTACT_A, { inferredLang: '__RAW__' }));
      }
      const base = defaultStaticRoutes(req.url, 'direct');
      if (base) return base;
      return makeJsonResponse({});
    });

    seedStore({ profileDrawerOpen: false });
    const { container, unmount } = await mountComponent(<InboxThreeColumn />);
    try {
      await act(async () => {
        findContactCard(container, 'Conflict3 Group G').click();
      });
      await flushReact(6);
      assert.ok(container.textContent.includes('CONFLICT3_SERVER_DELETED_A'));
      assert.ok(container.textContent.includes('CONFLICT3_SERVER_DELETED_B'));

      // Trigger T1
      mode = 'queue';
      await act(async () => {
        useAppStore.setState((s) => ({ inboxSyncTick: s.inboxSyncTick + 1 }));
      });
      await flushReact(2);
      assert.equal(deferredQueue.length, 1, 'Expected initial T1');

      // Conflict 1 while T1 is pending: upgrade 9002 + ack delivered + 25 burst1 messages
      await act(async () => {
        emitWSEvent({
          type: 'message.new',
          payload: {
            contact_id: 2,
            is_group: true,
            channel_id: CHANNEL_PRIVATE.id,
            channel_name: CHANNEL_PRIVATE.name,
            channel_type: 'personal_qr',
            share_mode: 'bound_private',
            last_msg_preview: 'CONFLICT3_MSG_A',
            last_msg_sent_at: isoAt(30),
            reclassified_from_inbound: true,
            unread_delta: 0,
            message: msg9002Corrected,
          },
        });
        emitWSEvent({
          type: 'message.ack',
          payload: {
            channel_id: CHANNEL_PRIVATE.id,
            wa_msg_ids: ['WA-9002'],
            message_ids: [9002],
            contact_ids: [2],
            ack_status: 'delivered',
          },
        });
        emitBurst(burst1);
      });
      await flushReact(4);

      deferredQueue[0].resolve(
        makeJsonResponse({
          ...makeTimelinePayload(groupG, {
            inferredLang: '__RAW__',
            messages: [msg9000DeletedA, msg9001DeletedB, msg9002OldIn],
          }),
          has_private_channel: false,
          sendable_channels: [CHANNEL_QR],
          default_channel_id: CHANNEL_QR.id,
        })
      );
      await flushReact(6);
      assert.ok(container.textContent.includes('手机App同步'));
      assert.ok(container.textContent.includes('B1_01') && container.textContent.includes('B1_25'));
      assert.equal(deferredQueue.length, 2, 'Expected immediate T2 after Conflict 1');

      // Conflict 2 while T2 is pending: 25 burst2 messages (evicts cache again)
      await act(async () => {
        emitBurst(burst2);
      });
      await flushReact(4);
      deferredQueue[1].resolve(
        makeJsonResponse({
          ...makeTimelinePayload(groupG, {
            inferredLang: '__RAW__',
            messages: [msg9000DeletedA, msg9001DeletedB, msg9002CorrectedDelivered, ...burst1],
          }),
          has_private_channel: true,
          sendable_channels: [CHANNEL_QR, CHANNEL_PRIVATE],
          default_channel_id: CHANNEL_PRIVATE.id,
        })
      );
      await flushReact(6);
      assert.ok(container.textContent.includes('B1_01') && container.textContent.includes('B2_25'));

      await waitMs(260);
      await flushReact(6);
      assert.equal(deferredQueue.length, 3, 'Expected quiet-period T3 after Conflict 2');

      // Conflict 3 while T3 is pending: 25 burst3 messages (evicts cache a third time)
      // T3 server snapshot drops 9001 (CONFLICT3_SERVER_DELETED_B) while still carrying 9000 (CONFLICT3_SERVER_DELETED_A)
      await act(async () => {
        emitBurst(burst3);
      });
      await flushReact(4);
      deferredQueue[2].resolve(
        makeJsonResponse({
          ...makeTimelinePayload(groupG, {
            inferredLang: '__RAW__',
            messages: [msg9000DeletedA, msg9002CorrectedDelivered, ...burst1, ...burst2],
          }),
          has_private_channel: true,
          sendable_channels: [CHANNEL_QR, CHANNEL_PRIVATE],
          default_channel_id: CHANNEL_PRIVATE.id,
        })
      );
      await flushReact(6);

      // Untouched old row 9001 omitted by T3 must NOT be resurrected from prev, while 9002 & all B1..B3 stay visible!
      assert.ok(
        !container.textContent.includes('CONFLICT3_SERVER_DELETED_B'),
        'T3 omitting untouched 9001 must remove it immediately even under cacheIncomplete'
      );
      assert.ok(container.textContent.includes('手机App同步'));
      assert.equal(
        findElements(container, (el) => el.tagName === 'SPAN' && el.getAttribute('title') === '已送达').length,
        1
      );
      assert.ok(container.textContent.includes('B1_01') && container.textContent.includes('B2_01') && container.textContent.includes('B3_25'));

      // Complete quiet (no WS events, no manual refresh): T4 must still be scheduled after 3rd conflict!
      await waitMs(260);
      await flushReact(6);
      assert.equal(
        deferredQueue.length,
        4,
        'After 3rd consecutive conflict and quiet period, T4 authoritative reconcile GET must still run'
      );

      // Resolve T4 with authoritative snapshot removing 9000 as well and containing all real messages
      deferredQueue[3].resolve(
        makeJsonResponse({
          ...makeTimelinePayload(
            { ...groupG, has_private_channel: true },
            { inferredLang: '__RAW__', messages: [msg9002CorrectedDelivered, ...burst1, ...burst2, ...burst3] }
          ),
          has_private_channel: true,
          sendable_channels: [CHANNEL_QR, CHANNEL_PRIVATE],
          default_channel_id: CHANNEL_PRIVATE.id,
        })
      );
      await flushReact(6);

      assert.ok(
        !container.textContent.includes('CONFLICT3_SERVER_DELETED_A'),
        'T4 authoritative snapshot must remove remaining server-deleted message 9000'
      );
      assert.ok(!container.textContent.includes('CONFLICT3_SERVER_DELETED_B'));
      assert.ok(container.textContent.includes('手机App同步'));
      assert.equal(
        findElements(container, (el) => el.tagName === 'SPAN' && el.getAttribute('title') === '已送达').length,
        1
      );
      assert.ok(container.textContent.includes('B1_01') && container.textContent.includes('B1_25'));
      assert.ok(container.textContent.includes('B2_01') && container.textContent.includes('B2_25'));
      assert.ok(container.textContent.includes('B3_01') && container.textContent.includes('B3_25'));

      // Quiet after clean convergence: NO polling!
      await waitMs(500);
      await flushReact(4);
      assert.equal(deferredQueue.length, 4, 'Must not poll after clean authoritative convergence');
    } finally {
      await unmount();
    }
  }

  // Part 2: Contact switch cancels pending quiet-period reconcile & blocks late GET response
  {
    const groupG = { ...CONTACT_B, id: 2, display_name: 'Switch Cancel Group', is_group: true, has_shared_main: true };
    const msgInit = makeMsg(9400, CHANNEL_QR, 'in', 'customer', 'SWITCH_INIT_MSG', 10);
    const burst1 = makeBurst('SWB1', 9410, 50);
    const burst2 = makeBurst('SWB2', 9450, 100);
    const deferredQueue: Deferred<Response>[] = [];
    let mode: 'initial' | 'queue' = 'initial';

    installFetchMock(async (req) => {
      if (req.url.startsWith('/api/v1/contacts') && !req.url.includes('/contacts/')) {
        return makeJsonResponse({ contacts: [CONTACT_A, groupG] });
      }
      if (req.url.startsWith('/api/v1/contacts/2/timeline')) {
        if (mode === 'initial') {
          return makeJsonResponse(makeTimelinePayload(groupG, { inferredLang: '__RAW__', messages: [msgInit] }));
        }
        const d = createDeferred<Response>();
        deferredQueue.push(d);
        return d.promise;
      }
      if (req.url.startsWith('/api/v1/contacts/1/timeline')) {
        return makeJsonResponse(makeTimelinePayload(CONTACT_A, { inferredLang: '__RAW__' }));
      }
      const base = defaultStaticRoutes(req.url, 'direct');
      if (base) return base;
      return makeJsonResponse({});
    });

    seedStore({ profileDrawerOpen: false });
    const { container, unmount } = await mountComponent(<InboxThreeColumn />);
    try {
      await act(async () => {
        findContactCard(container, 'Switch Cancel Group').click();
      });
      await flushReact(6);

      mode = 'queue';
      await act(async () => {
        useAppStore.setState((s) => ({ inboxSyncTick: s.inboxSyncTick + 1 }));
      });
      await flushReact(2);
      await act(async () => {
        emitBurst(burst1);
      });
      deferredQueue[0].resolve(
        makeJsonResponse(makeTimelinePayload(groupG, { inferredLang: '__RAW__', messages: [msgInit] }))
      );
      await flushReact(6);
      assert.equal(deferredQueue.length, 2, 'Expected T2');

      await act(async () => {
        emitBurst(burst2);
      });
      deferredQueue[1].resolve(
        makeJsonResponse(makeTimelinePayload(groupG, { inferredLang: '__RAW__', messages: [msgInit, ...burst1] }))
      );
      await flushReact(4);
      // Now quiet timer for T3 is armed. Immediately switch to Alice Client!
      const countAtSwitch = deferredQueue.length;
      await act(async () => {
        findContactCard(container, 'Alice Client').click();
      });
      await flushReact(6);
      await waitMs(300);
      await flushReact(4);
      assert.equal(
        deferredQueue.length,
        countAtSwitch,
        'Switching contacts must cancel scheduled quiet-period reconcile timer'
      );
      assert.ok(container.textContent.includes('ALICE_HISTORY_MSG'));
      assert.ok(!container.textContent.includes('SWB1_01') && !container.textContent.includes('SWB2_01'));
    } finally {
      await unmount();
    }
  }

  // Part 3: HTTP 403 and HTTP 404 release scheduled reconcile & block late stale GET responses
  for (const errStatus of [403, 404] as const) {
    const groupG = {
      ...CONTACT_B,
      id: 2,
      display_name: `Err ${errStatus} Group`,
      is_group: true,
      has_shared_main: true,
    };
    const msgInit = makeMsg(9500, CHANNEL_QR, 'in', 'customer', `ERR_${errStatus}_STALE`, 10);
    const burst = makeBurst(`E${errStatus}`, 9510, 50);
    const deferredQueue: Deferred<Response>[] = [];
    let mode: 'initial' | 'queue' = 'initial';

    installFetchMock(async (req) => {
      if (req.url.startsWith('/api/v1/contacts') && !req.url.includes('/contacts/')) {
        return makeJsonResponse({ contacts: [CONTACT_A, groupG] });
      }
      if (req.url.startsWith('/api/v1/contacts/2/timeline')) {
        if (mode === 'initial') {
          return makeJsonResponse(makeTimelinePayload(groupG, { inferredLang: '__RAW__', messages: [msgInit] }));
        }
        const d = createDeferred<Response>();
        deferredQueue.push(d);
        return d.promise;
      }
      if (req.url.startsWith('/api/v1/contacts/1/timeline')) {
        return makeJsonResponse(makeTimelinePayload(CONTACT_A, { inferredLang: '__RAW__' }));
      }
      const base = defaultStaticRoutes(req.url, 'direct');
      if (base) return base;
      return makeJsonResponse({});
    });

    seedStore({ profileDrawerOpen: false });
    const { container, unmount } = await mountComponent(<InboxThreeColumn />);
    try {
      await act(async () => {
        findContactCard(container, `Err ${errStatus} Group`).click();
      });
      await flushReact(6);

      mode = 'queue';
      await act(async () => {
        useAppStore.setState((s) => ({ inboxSyncTick: s.inboxSyncTick + 1 }));
      });
      await flushReact(2);
      await act(async () => {
        emitBurst(burst);
      });
      deferredQueue[0].resolve(
        makeJsonResponse(makeTimelinePayload(groupG, { inferredLang: '__RAW__', messages: [msgInit] }))
      );
      await flushReact(6);
      assert.equal(deferredQueue.length, 2, `Expected T2 before ${errStatus}`);

      // Trigger T3 while T2 is pending, then have T3 fail with 403/404 and resolve T2 late afterwards
      await act(async () => {
        useAppStore.setState((s) => ({ inboxSyncTick: s.inboxSyncTick + 1 }));
      });
      await flushReact(2);
      assert.equal(deferredQueue.length, 3, `Expected T3 for ${errStatus}`);

      deferredQueue[2].resolve(makeJsonResponse({ error: `HTTP ${errStatus}` }, errStatus));
      await flushReact(6);

      assert.ok(!container.textContent.includes(`ERR_${errStatus}_STALE`));
      assert.ok(!container.textContent.includes(`E${errStatus}_01`));

      // Late T2 resolves AFTER 403/404 -> must be ignored and must NOT resurrect contact or schedule reconcile!
      deferredQueue[1].resolve(
        makeJsonResponse(makeTimelinePayload(groupG, { inferredLang: '__RAW__', messages: [msgInit, ...burst] }))
      );
      await waitMs(300);
      await flushReact(6);

      assert.equal(
        deferredQueue.length,
        3,
        `HTTP ${errStatus} must release reconcile and block late stale GET from re-scheduling`
      );
      assert.ok(
        !container.textContent.includes(`ERR_${errStatus}_STALE`) && !container.textContent.includes(`E${errStatus}_01`),
        `Late stale GET after HTTP ${errStatus} must not resurrect timeline`
      );
    } finally {
      await unmount();
    }
  }

  // Part 4: Unmount while cacheIncomplete GET is pending (and with armed quiet timer), then resolve late GET AFTER unmount
  {
    const groupG = { ...CONTACT_B, id: 2, display_name: 'Unmount Group', is_group: true, has_shared_main: true };
    const msgInit = makeMsg(9600, CHANNEL_QR, 'in', 'customer', 'UNMOUNT_INIT', 10);
    const burst1 = makeBurst('UM1', 9610, 50);
    const burst2 = makeBurst('UM2', 9650, 100);
    const deferredQueue: Deferred<Response>[] = [];
    let mode: 'initial' | 'queue' = 'initial';

    installFetchMock(async (req) => {
      if (req.url.startsWith('/api/v1/contacts') && !req.url.includes('/contacts/')) {
        return makeJsonResponse({ contacts: [CONTACT_A, groupG] });
      }
      if (req.url.startsWith('/api/v1/contacts/2/timeline')) {
        if (mode === 'initial') {
          return makeJsonResponse(makeTimelinePayload(groupG, { inferredLang: '__RAW__', messages: [msgInit] }));
        }
        const d = createDeferred<Response>();
        deferredQueue.push(d);
        return d.promise;
      }
      if (req.url.startsWith('/api/v1/contacts/1/timeline')) {
        return makeJsonResponse(makeTimelinePayload(CONTACT_A, { inferredLang: '__RAW__' }));
      }
      const base = defaultStaticRoutes(req.url, 'direct');
      if (base) return base;
      return makeJsonResponse({});
    });

    seedStore({ profileDrawerOpen: false });
    const { container, unmount } = await mountComponent(<InboxThreeColumn />);
    let unmounted = false;
    try {
      await act(async () => {
        findContactCard(container, 'Unmount Group').click();
      });
      await flushReact(6);

      mode = 'queue';
      await act(async () => {
        useAppStore.setState((s) => ({ inboxSyncTick: s.inboxSyncTick + 1 }));
      });
      await flushReact(2);
      await act(async () => {
        emitBurst(burst1);
      });
      deferredQueue[0].resolve(
        makeJsonResponse(makeTimelinePayload(groupG, { inferredLang: '__RAW__', messages: [msgInit] }))
      );
      await flushReact(6);
      assert.equal(deferredQueue.length, 2, 'Expected T2 in flight');

      // Also create a second burst on T2, then unmount BEFORE T2 resolves!
      await act(async () => {
        emitBurst(burst2);
      });
      const fetchesAtUnmount = deferredQueue.length;
      await unmount();
      unmounted = true;

      // Resolve T2 AFTER unmount -> must be completely ignored, zero reconcile GETs or timers!
      deferredQueue[1].resolve(
        makeJsonResponse(makeTimelinePayload(groupG, { inferredLang: '__RAW__', messages: [msgInit, ...burst1] }))
      );
      await waitMs(320);
      await flushReact(4);
      assert.equal(
        deferredQueue.length,
        fetchesAtUnmount,
        'Late cacheIncomplete GET resolving after unmount must not issue follow-up GETs or schedule timers'
      );
    } finally {
      if (!unmounted) {
        await unmount();
      }
    }
  }

  console.log('[PASS] testConsecutiveTimelineConflictsQuietAuthoritativeConvergenceAndLifecycleCleanup');
}

async function testCacheIncompleteRespectsRequestBoundaryForServerUpdatesAndOmissions() {
  const baseMs = Date.UTC(2026, 3, 1, 19, 0, 0);
  const isoAt = (secOffset: number) => new Date(baseMs + secOffset * 1000).toISOString();

  const CHANNEL_PRIVATE = {
    id: 12,
    name: 'Private QR 12',
    phone: '+86138000012',
    channel_type: 'personal_qr',
    share_mode: 'bound_private',
    status: 'connected',
  };

  const makeMsg = (
    id: number,
    channel: any,
    dir: 'in' | 'out',
    source: string,
    content: string,
    offsetSec: number,
    ack: 'sent' | 'delivered' | 'read' = dir === 'in' ? 'read' : 'sent',
    extra: Record<string, any> = {}
  ) => ({
    id,
    contact_id: 2,
    channel_id: channel.id,
    channel_name: channel.name,
    channel_type: 'personal_qr',
    share_mode: channel.share_mode,
    wa_msg_id: `WA-BDRY-${id}`,
    direction: dir,
    source,
    msg_type: 'text',
    content,
    sent_at: isoAt(offsetSec),
    ack_status: ack,
    is_revoked: false,
    ...extra,
  });

  const makeBurst = (prefix: string, idBase: number, startSec: number) => {
    const out: any[] = [];
    for (let i = 1; i <= 25; i++) {
      out.push(
        makeMsg(
          idBase + i,
          CHANNEL_PRIVATE,
          'in',
          'customer',
          `${prefix}_${String(i).padStart(2, '0')}`,
          startSec + i,
          'read'
        )
      );
    }
    return out;
  };

  const emitBurst = (items: any[]) => {
    for (const m of items) {
      emitWSEvent({
        type: 'message.new',
        payload: {
          contact_id: 2,
          is_group: true,
          channel_id: CHANNEL_PRIVATE.id,
          channel_name: CHANNEL_PRIVATE.name,
          channel_type: 'personal_qr',
          share_mode: 'bound_private',
          last_msg_preview: m.content,
          last_msg_sent_at: m.sent_at,
          message: m,
        },
      });
    }
  };

  const failures: string[] = [];

  // Part 1 (Acceptance 1 & 3, admin contract): Preloaded row A (is_revoked=false) and B receive server updates
  // (A becomes is_revoked=true; B gets updated content/translated_text) on GET T1 while unrelated IDs hit 20-item eviction.
  // T1's first response must show server updates immediately, while protecting genuine in-flight WS correction/ACK on C and burst.
  try {
    const groupG = {
      ...CONTACT_B,
      id: 2,
      display_name: 'Revoke Boundary Group',
      is_group: true,
      member_count: 4,
      unread_count: 0,
      last_msg_preview: 'INFLIGHT_CORRECTED_C',
      last_msg_direction: 'in',
      last_msg_at: '19:00',
      last_msg_sent_at: isoAt(30),
      has_shared_main: true,
      has_private_channel: false,
    };
    const msgAInit = makeMsg(9701, CHANNEL_QR, 'out', 'workbench', 'ADMIN_PRELOADED_ROW_A', 10, 'sent');
    const msgBInit = makeMsg(9702, CHANNEL_QR, 'in', 'customer', 'SERVER_EDIT_BEFORE', 20, 'read', {
      translated_text: 'TRANS_BEFORE',
    });
    const msgCInit = makeMsg(9703, CHANNEL_QR, 'in', 'customer', 'INFLIGHT_CORRECTED_C', 30, 'read', {
      wa_msg_id: 'WA-9703',
    });

    const msgARevoked = { ...msgAInit, is_revoked: true };
    const msgBUpdated = {
      ...msgBInit,
      content: 'SERVER_EDIT_AFTER',
      translated_text: 'TRANS_AFTER',
    };
    const msgCCorrected = {
      ...msgCInit,
      channel_id: CHANNEL_PRIVATE.id,
      channel_name: CHANNEL_PRIVATE.name,
      share_mode: 'bound_private',
      direction: 'out',
      source: 'mobile_app',
      ack_status: 'sent',
    };
    const msgCCorrectedDelivered = { ...msgCCorrected, ack_status: 'delivered' };
    const burst1 = makeBurst('P1_BURST', 9710, 100);

    const deferredQueue: Deferred<Response>[] = [];
    let mode: 'initial' | 'queue' = 'initial';

    installFetchMock(async (req) => {
      if (req.url.startsWith('/api/v1/contacts') && !req.url.includes('/contacts/')) {
        return makeJsonResponse({ contacts: [CONTACT_A, groupG] });
      }
      if (req.url.startsWith('/api/v1/contacts/2/timeline')) {
        if (mode === 'initial') {
          return makeJsonResponse({
            ...makeTimelinePayload(groupG, {
              inferredLang: '__RAW__',
              messages: [msgAInit, msgBInit, msgCInit],
            }),
            has_private_channel: false,
            sendable_channels: [CHANNEL_QR],
            default_channel_id: CHANNEL_QR.id,
          });
        }
        const d = createDeferred<Response>();
        deferredQueue.push(d);
        return d.promise;
      }
      if (req.url.startsWith('/api/v1/contacts/1/timeline')) {
        return makeJsonResponse(makeTimelinePayload(CONTACT_A, { inferredLang: '__RAW__' }));
      }
      const base = defaultStaticRoutes(req.url, 'direct');
      if (base) return base;
      return makeJsonResponse({});
    });

    seedStore({
      user: {
        id: 1,
        username: 'admin',
        display_name: 'Admin',
        role: 'admin',
        is_active: true,
      } as any,
      profileDrawerOpen: false,
    });
    const { container, unmount } = await mountComponent(<InboxThreeColumn />);
    try {
      await act(async () => {
        findContactCard(container, 'Revoke Boundary Group').click();
      });
      await flushReact(6);

      assert.ok(container.textContent.includes('ADMIN_PRELOADED_ROW_A'));
      assert.ok(container.textContent.includes('SERVER_EDIT_BEFORE'));
      assert.ok(container.textContent.includes('TRANS_BEFORE'));
      assert.ok(container.textContent.includes('INFLIGHT_CORRECTED_C'));
      assert.ok(!container.textContent.includes('防撤回黑匣子固证'));
      assert.ok(!container.textContent.includes('手机App同步'));

      mode = 'queue';
      await act(async () => {
        useAppStore.setState((s) => ({ inboxSyncTick: s.inboxSyncTick + 1 }));
      });
      await flushReact(2);
      assert.equal(deferredQueue.length, 1, 'Expected T1 timeline request');

      // During T1: ZERO WS events for 9701 or 9702; genuine in-flight correction+ACK on 9703 + 25 burst msgs
      await act(async () => {
        emitWSEvent({
          type: 'message.new',
          payload: {
            contact_id: 2,
            is_group: true,
            channel_id: CHANNEL_PRIVATE.id,
            channel_name: CHANNEL_PRIVATE.name,
            channel_type: 'personal_qr',
            share_mode: 'bound_private',
            last_msg_preview: 'INFLIGHT_CORRECTED_C',
            last_msg_sent_at: isoAt(30),
            reclassified_from_inbound: true,
            unread_delta: 0,
            message: msgCCorrected,
          },
        });
        emitWSEvent({
          type: 'message.ack',
          payload: {
            channel_id: CHANNEL_PRIVATE.id,
            wa_msg_ids: ['WA-9703'],
            message_ids: [9703],
            contact_ids: [2],
            ack_status: 'delivered',
          },
        });
        emitBurst(burst1);
      });
      await flushReact(4);

      // Resolve T1 with server updates on 9701 (is_revoked=true) & 9702 (updated text), stale 9703, and no burst1
      deferredQueue[0].resolve(
        makeJsonResponse({
          ...makeTimelinePayload(groupG, {
            inferredLang: '__RAW__',
            messages: [msgARevoked, msgBUpdated, msgCInit],
          }),
          has_private_channel: false,
          sendable_channels: [CHANNEL_QR],
          default_channel_id: CHANNEL_QR.id,
        })
      );
      await flushReact(6);

      assert.ok(
        container.textContent.includes('防撤回黑匣子固证'),
        'Part 1: First T1 response under cacheIncomplete must immediately render server is_revoked=true for untouched row A'
      );
      assert.ok(container.textContent.includes('ADMIN_PRELOADED_ROW_A'));
      assert.ok(
        container.textContent.includes('SERVER_EDIT_AFTER') &&
          !container.textContent.includes('SERVER_EDIT_BEFORE') &&
          container.textContent.includes('TRANS_AFTER'),
        'Part 1: First T1 response under cacheIncomplete must immediately render updated server content/translation for untouched row B'
      );
      assert.ok(
        container.textContent.includes('手机App同步'),
        'Part 1: Genuine in-flight WS correction on C must remain protected'
      );
      assert.equal(
        findElements(container, (el) => el.tagName === 'SPAN' && el.getAttribute('title') === '已送达').length,
        1,
        'Part 1: Genuine in-flight ACK on C must remain protected'
      );
      for (let i = 1; i <= 25; i++) {
        const tag = `P1_BURST_${String(i).padStart(2, '0')}`;
        assert.ok(container.textContent.includes(tag), `Part 1: In-flight ${tag} must remain visible`);
      }

      assert.equal(deferredQueue.length, 2, 'Part 1: Expected automatic reconcile T2 after cacheIncomplete T1');
      deferredQueue[1].resolve(
        makeJsonResponse({
          ...makeTimelinePayload(
            { ...groupG, has_private_channel: true },
            { inferredLang: '__RAW__', messages: [msgARevoked, msgBUpdated, msgCCorrectedDelivered, ...burst1] }
          ),
          has_private_channel: true,
          sendable_channels: [CHANNEL_QR, CHANNEL_PRIVATE],
          default_channel_id: CHANNEL_PRIVATE.id,
        })
      );
      await flushReact(6);
      assert.ok(container.textContent.includes('防撤回黑匣子固证'));
      assert.ok(container.textContent.includes('SERVER_EDIT_AFTER'));
      assert.ok(container.textContent.includes('手机App同步'));

      await waitMs(400);
      await flushReact(4);
      assert.equal(deferredQueue.length, 2, 'Part 1: Must stop polling after clean convergence');
    } finally {
      await unmount();
    }
  } catch (err: any) {
    failures.push(`Part 1 failed: ${err?.message || String(err)}`);
  }

  // Part 2 (Acceptance 2 & 3, agent contract): Row A only had a WS event during previous GET T1,
  // and row 9803 only had a WS translation patch during T1; next authoritative GET T2 omits both
  // while other rows again trigger 20-item cache eviction. Both must disappear immediately on T2
  // WITHOUT waiting for quiet T3, while genuine in-flight events after T2 start stay protected.
  try {
    const groupG = {
      ...CONTACT_B,
      id: 2,
      display_name: 'PrevWindow Omission Group',
      is_group: true,
      member_count: 4,
      unread_count: 0,
      last_msg_preview: 'P2_INFLIGHT_D',
      last_msg_direction: 'in',
      last_msg_at: '19:05',
      last_msg_sent_at: isoAt(30),
      has_shared_main: true,
      has_private_channel: false,
    };
    const msgInit = makeMsg(9800, CHANNEL_QR, 'in', 'customer', 'P2_BASE_MSG', 10, 'read');
    const msgDInit = makeMsg(9802, CHANNEL_QR, 'in', 'customer', 'P2_INFLIGHT_D', 30, 'read', {
      wa_msg_id: 'WA-9802',
    });
    const msgPrevMutatedInit = makeMsg(9803, CHANNEL_QR, 'in', 'customer', 'PREV_WINDOW_MUTATED_A2', 32, 'read');
    const msgANew = makeMsg(9801, CHANNEL_PRIVATE, 'in', 'customer', 'PREV_WINDOW_ONLY_ROW_A', 35, 'read');
    const msgDCorrectedRead = {
      ...msgDInit,
      channel_id: CHANNEL_PRIVATE.id,
      channel_name: CHANNEL_PRIVATE.name,
      share_mode: 'bound_private',
      direction: 'out',
      source: 'mobile_app',
      ack_status: 'read',
    };
    const burst1 = makeBurst('P2_B1', 9810, 100);
    const burst2 = makeBurst('P2_B2', 9850, 200);

    const deferredQueue: Deferred<Response>[] = [];
    let mode: 'initial' | 'queue' = 'initial';

    installFetchMock(async (req) => {
      if (req.url.startsWith('/api/v1/contacts') && !req.url.includes('/contacts/')) {
        return makeJsonResponse({ contacts: [CONTACT_A, groupG] });
      }
      if (req.url.startsWith('/api/v1/contacts/2/timeline')) {
        if (mode === 'initial') {
          return makeJsonResponse({
            ...makeTimelinePayload(groupG, {
              inferredLang: '__RAW__',
              messages: [msgInit, msgDInit, msgPrevMutatedInit],
            }),
            has_private_channel: false,
            sendable_channels: [CHANNEL_QR],
            default_channel_id: CHANNEL_QR.id,
          });
        }
        const d = createDeferred<Response>();
        deferredQueue.push(d);
        return d.promise;
      }
      if (req.url.startsWith('/api/v1/contacts/1/timeline')) {
        return makeJsonResponse(makeTimelinePayload(CONTACT_A, { inferredLang: '__RAW__' }));
      }
      const base = defaultStaticRoutes(req.url, 'direct');
      if (base) return base;
      return makeJsonResponse({});
    });

    seedStore({ profileDrawerOpen: false });
    const { container, unmount } = await mountComponent(<InboxThreeColumn />);
    try {
      await act(async () => {
        findContactCard(container, 'PrevWindow Omission Group').click();
      });
      await flushReact(6);
      assert.ok(container.textContent.includes('P2_BASE_MSG'));
      assert.ok(container.textContent.includes('PREV_WINDOW_MUTATED_A2'));

      mode = 'queue';
      await act(async () => {
        useAppStore.setState((s) => ({ inboxSyncTick: s.inboxSyncTick + 1 }));
      });
      await flushReact(2);
      assert.equal(deferredQueue.length, 1, 'Expected T1 timeline request');

      // During T1 window: 9801 arrives via WS, 9803 receives WS translation patch, plus 25 burst1 msgs
      await act(async () => {
        emitWSEvent({
          type: 'message.new',
          payload: {
            contact_id: 2,
            is_group: true,
            channel_id: CHANNEL_PRIVATE.id,
            channel_name: CHANNEL_PRIVATE.name,
            channel_type: 'personal_qr',
            share_mode: 'bound_private',
            last_msg_preview: msgANew.content,
            last_msg_sent_at: msgANew.sent_at,
            message: msgANew,
          },
        });
        emitWSEvent({
          type: 'message.translated',
          payload: {
            contact_id: 2,
            message_id: 9803,
            translated_text: 'PREV_WINDOW_TRANS_A2',
          },
        });
        emitBurst(burst1);
      });
      await flushReact(4);

      deferredQueue[0].resolve(
        makeJsonResponse({
          ...makeTimelinePayload(groupG, {
            inferredLang: '__RAW__',
            messages: [msgInit, msgDInit, msgPrevMutatedInit],
          }),
          has_private_channel: false,
          sendable_channels: [CHANNEL_QR],
          default_channel_id: CHANNEL_QR.id,
        })
      );
      await flushReact(6);

      assert.ok(container.textContent.includes('PREV_WINDOW_ONLY_ROW_A'));
      assert.ok(container.textContent.includes('PREV_WINDOW_TRANS_A2'));
      assert.ok(container.textContent.includes('P2_B1_01') && container.textContent.includes('P2_B1_25'));
      assert.equal(deferredQueue.length, 2, 'Expected immediate reconcile T2 after T1');

      // During T2 window: ZERO events on 9801 or 9803; genuine in-flight correction+ACK on 9802 + 25 burst2 msgs
      await act(async () => {
        emitWSEvent({
          type: 'message.new',
          payload: {
            contact_id: 2,
            is_group: true,
            channel_id: CHANNEL_PRIVATE.id,
            channel_name: CHANNEL_PRIVATE.name,
            channel_type: 'personal_qr',
            share_mode: 'bound_private',
            last_msg_preview: 'P2_INFLIGHT_D',
            last_msg_sent_at: isoAt(30),
            reclassified_from_inbound: true,
            unread_delta: 0,
            message: { ...msgDCorrectedRead, ack_status: 'sent' },
          },
        });
        emitWSEvent({
          type: 'message.ack',
          payload: {
            channel_id: CHANNEL_PRIVATE.id,
            wa_msg_ids: ['WA-9802'],
            message_ids: [9802],
            contact_ids: [2],
            ack_status: 'read',
          },
        });
        emitBurst(burst2);
      });
      await flushReact(4);

      // Authoritative T2 omits BOTH 9801 and 9803 (revoked/hidden for agent), while not yet containing 9802's correction or burst2
      deferredQueue[1].resolve(
        makeJsonResponse({
          ...makeTimelinePayload(groupG, {
            inferredLang: '__RAW__',
            messages: [msgInit, msgDInit, ...burst1],
          }),
          has_private_channel: true,
          sendable_channels: [CHANNEL_QR, CHANNEL_PRIVATE],
          default_channel_id: CHANNEL_PRIVATE.id,
        })
      );
      await flushReact(6);

      // Must disappear immediately on T2 response BEFORE quiet T3 fires!
      assert.equal(deferredQueue.length, 2, 'Must assert on T2 response before quiet T3 runs');
      assert.ok(
        !container.textContent.includes('PREV_WINDOW_ONLY_ROW_A'),
        'Part 2: Row A mutated only in previous T1 window and omitted by T2 must vanish immediately on T2 response'
      );
      assert.ok(
        !container.textContent.includes('PREV_WINDOW_MUTATED_A2') &&
          !container.textContent.includes('PREV_WINDOW_TRANS_A2'),
        'Part 2: Row 9803 translated only in previous T1 window and omitted by T2 must vanish immediately on T2 response'
      );
      assert.ok(container.textContent.includes('P2_BASE_MSG'));
      assert.ok(container.textContent.includes('P2_B1_01') && container.textContent.includes('P2_B1_25'));
      assert.ok(container.textContent.includes('手机App同步'), 'Part 2: In-flight correction on D must stay protected');
      assert.equal(
        findElements(container, (el) => el.tagName === 'SPAN' && el.getAttribute('title') === '客户已读').length,
        1,
        'Part 2: In-flight read ACK on D must stay protected'
      );
      for (let i = 1; i <= 25; i++) {
        const tag = `P2_B2_${String(i).padStart(2, '0')}`;
        assert.ok(container.textContent.includes(tag), `Part 2: In-flight ${tag} must remain visible`);
      }

      // Quiet period runs T3 cleanly and stops polling
      await waitMs(260);
      await flushReact(6);
      assert.equal(deferredQueue.length, 3, 'Part 2: Expected quiet reconcile T3 for burst2');
      deferredQueue[2].resolve(
        makeJsonResponse({
          ...makeTimelinePayload(
            { ...groupG, has_private_channel: true },
            { inferredLang: '__RAW__', messages: [msgInit, msgDCorrectedRead, ...burst1, ...burst2] }
          ),
          has_private_channel: true,
          sendable_channels: [CHANNEL_QR, CHANNEL_PRIVATE],
          default_channel_id: CHANNEL_PRIVATE.id,
        })
      );
      await flushReact(6);
      assert.ok(!container.textContent.includes('PREV_WINDOW_ONLY_ROW_A'));
      assert.ok(!container.textContent.includes('PREV_WINDOW_MUTATED_A2'));
      assert.ok(container.textContent.includes('手机App同步'));
      assert.equal(
        findElements(container, (el) => el.tagName === 'SPAN' && el.getAttribute('title') === '客户已读').length,
        1
      );
      assert.ok(container.textContent.includes('P2_B1_01') && container.textContent.includes('P2_B2_25'));

      await waitMs(400);
      await flushReact(4);
      assert.equal(deferredQueue.length, 3, 'Part 2: Must stop polling after quiet T3 convergence');
    } finally {
      await unmount();
    }
  } catch (err: any) {
    failures.push(`Part 2 failed: ${err?.message || String(err)}`);
  }

  assert.equal(failures.length, 0, failures.join('\n'));
  console.log('[PASS] testCacheIncompleteRespectsRequestBoundaryForServerUpdatesAndOmissions');
}

async function main() {
  await testDraftIsolationAndBlockedSwitch();
  await testStaleTranslationDoesNotOverwriteEditedDraftOrNewContact();
  await testColdDmConfirmClearsOnSwitchAndSendsFrozenSnapshot();
  await testOutboundAndWhisperAndStaleTimelineDoNotDropNewContactTimeline();
  await testAttachmentSendBindsToActiveContact();
  await testCopilotDrawerAtomicConfirmUI();
  await testInflightCacheProtectionVsRevokedMessageAnd50FollowUpLimit();
  await testOutOfOrderRealtimeDoesNotRegressSummaryOrWabaWindow();
  await testContactsGetVsNewerWsAndOutOfOrderContactsGets();
  await testFastClientClockOptimisticFailAndSuccessDoNotSwallowNewerInbound();
  await testSlowOutboundConfirmPreservesNewerUnreadAfterSwitchingAway();
  await testUnreadOverlapLateInboundSameTimestampDupReplayPartialFullAndOver50();
  await testGroupDualChannelMobileAppCorrectionPreservesOtherUnreadsAndIsIdempotent();
  await testGroupSelectedTimelineAndCardRetainMobileOutboundOnStaleInboundReplay();
  await testGroupTimelineGetVsWsCorrectionBothOrdersAndIsolation();
  await testAckDisambiguationAcrossChannelsAndGroupsAfterRefresh();
  await testInflightGetVsWsCorrectionWith25MessagesTtlAndReverseOrder();
  await testConsecutiveTimelineConflictsQuietAuthoritativeConvergenceAndLifecycleCleanup();
  await testCacheIncompleteRespectsRequestBoundaryForServerUpdatesAndOmissions();
  console.log('ALL UI REGRESSION TESTS PASSED (19/19)');
}

main()
  .then(() => {
    process.exit(0);
  })
  .catch((err) => {
    console.error(err);
    process.exit(1);
  });
