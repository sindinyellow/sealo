import { create } from 'zustand';
import {
  apiFetch,
  getStoredToken,
  RiskAlert,
  setStoredToken,
  User,
  WorkspaceStats,
} from '../lib/api';
import {
  DEFAULT_LANG_DICTIONARY,
  DEFAULT_STAGE_DICTIONARY,
  DEFAULT_TAG_DICTIONARY,
  LangDictItem,
  StageDictItem,
  TagDictItem,
} from '../lib/dictionary';
import { toast } from '../components/ui/Toast';

export type NavTab =
  | 'inbox'
  | 'dashboard'
  | 'crm'
  | 'ai_service'
  | 'channels'
  | 'alerts'
  | 'seats'
  | 'dictionaries'
  | 'settings';

export interface ActiveInboxContext {
  contactId: number;
  displayName: string;
  primaryPhone: string;
  countryCode: string;
  stage: string;
  qualStatus?: string;
  aiTakeover: boolean;
  targetLang: string;
  isGroup: boolean;
  lastInboundText?: string;
  handoffReason?: string;
}

export interface ComposerFillRequest {
  seq: number;
  contactId?: number | null;
  chineseText?: string;
  finalText?: string;
  targetLang?: string;
}

export interface RealtimeWSFrame {
  type: string;
  timestamp?: number;
  payload?: any;
}

type WSEventListener = (frame: RealtimeWSFrame) => void;
const wsEventListeners = new Set<WSEventListener>();

export function subscribeWSEvents(listener: WSEventListener): () => void {
  wsEventListeners.add(listener);
  return () => {
    wsEventListeners.delete(listener);
  };
}

interface AppState {
  loading: boolean;
  initialized: boolean;
  companyName: string;
  enableSandboxSim: boolean;
  user: User | null;
  stats: WorkspaceStats;
  theme: 'light' | 'dark';
  sidebarCollapsed: boolean;
  ownerTreeCollapsed: boolean;
  profileDrawerOpen: boolean;
  activeTab: NavTab;
  wsConnected: boolean;
  eventTick: number;
  inboxSyncTick: number;
  latestQRMap: Record<number, string>;
  liveBannerAlert: RiskAlert | null;
  stageDict: StageDictItem[];
  tagDict: TagDictItem[];
  langDict: LangDictItem[];
  dictModalState: { open: boolean; tab: 'stages' | 'tags' | 'languages' };
  inboxFocusContactId: number | null;
  activeInboxContactId: number | null;
  activeInboxContext: ActiveInboxContext | null;
  composerFillRequest: ComposerFillRequest | null;
  pendingCopilotPrompt: { seq: number; prompt: string } | null;
  copilotOpen: boolean;
  whisperReadMap: Record<number, number>;

  setTheme: (theme: 'light' | 'dark') => void;
  toggleTheme: () => void;
  toggleSidebar: () => void;
  toggleOwnerTree: () => void;
  toggleProfileDrawer: () => void;
  setActiveTab: (tab: NavTab) => void;
  setCopilotOpen: (open: boolean) => void;
  toggleCopilot: () => void;
  setActiveInboxContactId: (contactId: number | null) => void;
  setActiveInboxContext: (ctx: ActiveInboxContext | null) => void;
  fillInboxComposer: (payload: Omit<ComposerFillRequest, 'seq'>) => void;
  clearComposerFillRequest: () => void;
  triggerCopilotPrompt: (prompt: string) => void;
  clearPendingCopilotPrompt: () => void;
  openContactInInbox: (contactId: number) => void;
  clearInboxFocusContact: () => void;
  markWhisperRead: (contactId: number, whisperId: number) => void;
  openDictModal: (tab?: 'stages' | 'tags' | 'languages') => void;
  closeDictModal: () => void;
  loadDictionaries: () => Promise<void>;
  setStageDict: (stages: StageDictItem[]) => void;
  setTagDict: (tags: TagDictItem[]) => void;
  setLangDict: (languages: LangDictItem[]) => void;
  dismissBannerAlert: () => void;
  bootstrap: () => Promise<void>;
  setSession: (token: string, user: User, companyName: string) => void;
  refreshMe: () => Promise<void>;
  logout: () => void;
  connectWS: () => void;
}

let wsInstance: WebSocket | null = null;
let wsReconnectTimer: number | null = null;
let wsReconnectAttempt = 0;
let wsHasConnectedOnce = false;
let wsManualClose = false;
let wsBrowserListenersBound = false;
const notifiedFollowUpIds = new Set<number>();

function clearWSReconnectTimer() {
  if (wsReconnectTimer !== null) {
    window.clearTimeout(wsReconnectTimer);
    wsReconnectTimer = null;
  }
}

function scheduleWSReconnect(connectFn: () => void) {
  if (wsManualClose || !getStoredToken() || wsReconnectTimer !== null) {
    return;
  }
  const delay = Math.min(5000, Math.round(500 * Math.pow(1.6, wsReconnectAttempt)));
  wsReconnectAttempt = Math.min(wsReconnectAttempt + 1, 8);
  wsReconnectTimer = window.setTimeout(() => {
    wsReconnectTimer = null;
    connectFn();
  }, delay);
}

export function emitWSEvent(frame: RealtimeWSFrame) {
  wsEventListeners.forEach((fn) => {
    try {
      fn(frame);
    } catch {
      // isolate subscriber errors
    }
  });
}

function whisperReadStorageKey(userId: number): string {
  return `sealo_whisper_read_v1_${userId}`;
}

function loadWhisperReadMap(userId?: number | null): Record<number, number> {
  if (!userId) return {};
  try {
    const raw = localStorage.getItem(whisperReadStorageKey(userId));
    if (!raw) return {};
    const parsed = JSON.parse(raw);
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) return {};
    const out: Record<number, number> = {};
    for (const [k, v] of Object.entries(parsed)) {
      const cid = Number(k);
      const wid = Number(v);
      if (Number.isFinite(cid) && cid > 0 && Number.isFinite(wid) && wid > 0) {
        out[cid] = wid;
      }
    }
    return out;
  } catch {
    return {};
  }
}

function saveWhisperReadMap(userId: number, map: Record<number, number>) {
  try {
    localStorage.setItem(whisperReadStorageKey(userId), JSON.stringify(map));
  } catch {
    // ignore storage quota errors
  }
}

function initTheme(): 'light' | 'dark' {
  const saved = localStorage.getItem('sealo_theme');
  const mode = saved === 'dark' ? 'dark' : 'light';
  document.documentElement.classList.toggle('dark', mode === 'dark');
  return mode;
}

export const useAppStore = create<AppState>((set, get) => ({
  loading: true,
  initialized: true,
  companyName: 'Sealo',
  enableSandboxSim: false,
  user: null,
  stats: { active_seats: 0, total_channels: 0, open_alerts: 0 },
  theme: initTheme(),
  sidebarCollapsed: localStorage.getItem('sealo_sidebar_collapsed') !== '0',
  ownerTreeCollapsed: localStorage.getItem('sealo_owner_tree_collapsed') === '1',
  profileDrawerOpen: localStorage.getItem('sealo_profile_drawer') !== '0',
  activeTab: 'inbox',
  wsConnected: false,
  eventTick: 0,
  inboxSyncTick: 0,
  latestQRMap: {},
  liveBannerAlert: null,
  stageDict: DEFAULT_STAGE_DICTIONARY,
  tagDict: DEFAULT_TAG_DICTIONARY,
  langDict: DEFAULT_LANG_DICTIONARY,
  dictModalState: { open: false, tab: 'stages' },
  inboxFocusContactId: null,
  activeInboxContactId: null,
  activeInboxContext: null,
  composerFillRequest: null,
  pendingCopilotPrompt: null,
  copilotOpen: false,
  whisperReadMap: {},

  setTheme: (theme) => {
    localStorage.setItem('sealo_theme', theme);
    document.documentElement.classList.toggle('dark', theme === 'dark');
    set({ theme });
  },

  toggleTheme: () => {
    const next = get().theme === 'dark' ? 'light' : 'dark';
    get().setTheme(next);
  },

  toggleSidebar: () => {
    const next = !get().sidebarCollapsed;
    localStorage.setItem('sealo_sidebar_collapsed', next ? '1' : '0');
    set({ sidebarCollapsed: next });
  },

  toggleOwnerTree: () => {
    const next = !get().ownerTreeCollapsed;
    localStorage.setItem('sealo_owner_tree_collapsed', next ? '1' : '0');
    set({ ownerTreeCollapsed: next });
  },

  toggleProfileDrawer: () => {
    const next = !get().profileDrawerOpen;
    localStorage.setItem('sealo_profile_drawer', next ? '1' : '0');
    const yieldCopilot =
      next && typeof window !== 'undefined' && window.innerWidth < 1700;
    set((st) => ({
      profileDrawerOpen: next,
      copilotOpen: yieldCopilot ? false : st.copilotOpen,
    }));
  },

  setActiveTab: (activeTab) =>
    set((st) => {
      if (activeTab === 'inbox' && st.activeTab !== 'inbox') {
        localStorage.setItem('sealo_sidebar_collapsed', '1');
        return { activeTab, sidebarCollapsed: true };
      }
      return { activeTab };
    }),
  setCopilotOpen: (copilotOpen) =>
    set((st) => {
      const yieldProfile =
        copilotOpen && typeof window !== 'undefined' && window.innerWidth < 1700;
      return {
        copilotOpen,
        profileDrawerOpen: yieldProfile ? false : st.profileDrawerOpen,
      };
    }),
  toggleCopilot: () =>
    set((st) => {
      const next = !st.copilotOpen;
      const yieldProfile =
        next && typeof window !== 'undefined' && window.innerWidth < 1700;
      return {
        copilotOpen: next,
        profileDrawerOpen: yieldProfile ? false : st.profileDrawerOpen,
      };
    }),
  setActiveInboxContactId: (activeInboxContactId) => set({ activeInboxContactId }),
  setActiveInboxContext: (activeInboxContext) => set({ activeInboxContext }),
  fillInboxComposer: (payload) =>
    set({
      composerFillRequest: {
        seq: Date.now() + Math.random(),
        ...payload,
      },
    }),
  clearComposerFillRequest: () => set({ composerFillRequest: null }),
  triggerCopilotPrompt: (prompt) =>
    set((st) => {
      const yieldProfile =
        typeof window !== 'undefined' && window.innerWidth < 1700;
      return {
        copilotOpen: true,
        profileDrawerOpen: yieldProfile ? false : st.profileDrawerOpen,
        pendingCopilotPrompt: { seq: Date.now() + Math.random(), prompt },
      };
    }),
  clearPendingCopilotPrompt: () => set({ pendingCopilotPrompt: null }),
  openContactInInbox: (contactId) =>
    set((st) => {
      if (st.activeTab !== 'inbox') {
        localStorage.setItem('sealo_sidebar_collapsed', '1');
        return { activeTab: 'inbox', sidebarCollapsed: true, inboxFocusContactId: contactId };
      }
      return { activeTab: 'inbox', inboxFocusContactId: contactId };
    }),
  clearInboxFocusContact: () => set({ inboxFocusContactId: null }),
  markWhisperRead: (contactId, whisperId) => {
    if (!contactId || !whisperId || whisperId <= 0) return;
    set((st) => {
      const prev = st.whisperReadMap[contactId] || 0;
      if (prev >= whisperId) return st;
      const next = { ...st.whisperReadMap, [contactId]: whisperId };
      if (st.user?.id) {
        saveWhisperReadMap(st.user.id, next);
      }
      return { whisperReadMap: next };
    });
  },
  openDictModal: (tab = 'stages') => set({ dictModalState: { open: true, tab } }),
  closeDictModal: () =>
    set((st) => ({ dictModalState: { ...st.dictModalState, open: false } })),
  loadDictionaries: async () => {
    try {
      const res = await apiFetch<{
        stages: StageDictItem[];
        tags: TagDictItem[];
        languages?: LangDictItem[];
      }>('/api/v1/dictionaries');
      if (Array.isArray(res.stages) && res.stages.length > 0) {
        set({ stageDict: res.stages });
      }
      if (Array.isArray(res.tags)) {
        set({ tagDict: res.tags });
      }
      if (Array.isArray(res.languages) && res.languages.length > 0) {
        set({ langDict: res.languages });
      }
    } catch {
      // keep fallback defaults
    }
  },
  setStageDict: (stageDict) => set({ stageDict }),
  setTagDict: (tagDict) => set({ tagDict }),
  setLangDict: (langDict) => set({ langDict }),
  dismissBannerAlert: () => set({ liveBannerAlert: null }),

  bootstrap: async () => {
    set({ loading: true });
    try {
      const status = await apiFetch<{
        initialized: boolean;
        company_name: string;
      }>('/api/v1/bootstrap/status');

      set({
        initialized: status.initialized,
        companyName: status.company_name,
      });

      if (status.initialized && getStoredToken()) {
        await get().refreshMe();
        get().connectWS();
      }
    } catch {
      setStoredToken(null);
      set({ user: null });
    } finally {
      set({ loading: false });
    }
  },

  setSession: (token, user, companyName) => {
    setStoredToken(token);
    set({
      initialized: true,
      user,
      companyName,
      activeTab: 'inbox',
      whisperReadMap: loadWhisperReadMap(user.id),
    });
    get().refreshMe();
    get().connectWS();
  },

  refreshMe: async () => {
    try {
      const me = await apiFetch<{
        user: User;
        company_name: string;
        enable_sandbox_sim?: boolean;
        stats: WorkspaceStats;
      }>('/api/v1/me');
      set({
        user: me.user,
        companyName: me.company_name,
        enableSandboxSim: Boolean(me.enable_sandbox_sim),
        stats: me.stats,
        whisperReadMap: loadWhisperReadMap(me.user.id),
      });
      await get().loadDictionaries();
    } catch {
      setStoredToken(null);
      set({ user: null, whisperReadMap: {} });
    }
  },

  logout: () => {
    wsManualClose = true;
    wsHasConnectedOnce = false;
    wsReconnectAttempt = 0;
    clearWSReconnectTimer();
    if (wsInstance) {
      wsInstance.close();
      wsInstance = null;
    }
    notifiedFollowUpIds.clear();
    setStoredToken(null);
    set({
      user: null,
      wsConnected: false,
      activeTab: 'inbox',
      liveBannerAlert: null,
      inboxFocusContactId: null,
      activeInboxContactId: null,
      activeInboxContext: null,
      composerFillRequest: null,
      pendingCopilotPrompt: null,
      copilotOpen: false,
      whisperReadMap: {},
    });
  },

  connectWS: () => {
    wsManualClose = false;
    const token = getStoredToken();
    if (!token) return;
    if (
      wsInstance &&
      (wsInstance.readyState === WebSocket.OPEN || wsInstance.readyState === WebSocket.CONNECTING)
    ) {
      return;
    }

    if (!wsBrowserListenersBound && typeof window !== 'undefined' && typeof document !== 'undefined') {
      wsBrowserListenersBound = true;
      const triggerImmediateReconnect = () => {
        if (wsManualClose || !getStoredToken()) return;
        if (!wsInstance || wsInstance.readyState === WebSocket.CLOSED) {
          wsReconnectAttempt = 0;
          clearWSReconnectTimer();
          useAppStore.getState().connectWS();
        }
      };
      window.addEventListener('online', triggerImmediateReconnect);
      document.addEventListener('visibilitychange', () => {
        if (document.visibilityState === 'visible') {
          triggerImmediateReconnect();
        }
      });
    }

    clearWSReconnectTimer();
    const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
    const url = `${proto}//${window.location.host}/api/v1/ws?token=${encodeURIComponent(token)}`;
    const ws = new WebSocket(url);
    wsInstance = ws;

    ws.onopen = () => {
      if (wsInstance !== ws) return;
      clearWSReconnectTimer();
      wsReconnectAttempt = 0;
      const isReconnect = wsHasConnectedOnce;
      wsHasConnectedOnce = true;
      set({ wsConnected: true });
      if (isReconnect) {
        set((st) => ({
          eventTick: st.eventTick + 1,
          inboxSyncTick: st.inboxSyncTick + 1,
        }));
        get().refreshMe();
        emitWSEvent({ type: 'ws.reconnected', timestamp: Date.now(), payload: {} });
      }
    };
    ws.onmessage = (ev) => {
      try {
        const frame = JSON.parse(ev.data) as RealtimeWSFrame;
        emitWSEvent(frame);

        if (frame.type === 'channel.qr' && frame.payload?.channel_id) {
          set((st) => ({
            latestQRMap: {
              ...st.latestQRMap,
              [frame.payload.channel_id]: frame.payload.qr_data,
            },
          }));
        } else if (frame.type === 'alert.new' && frame.payload) {
          set((st) => ({
            liveBannerAlert: frame.payload as RiskAlert,
            eventTick: st.eventTick + 1,
            inboxSyncTick: st.inboxSyncTick + 1,
          }));
          get().refreshMe();
        } else if (frame.type === 'dictionary.updated' && frame.payload) {
          set((st) => ({
            stageDict: Array.isArray(frame.payload.stages) ? frame.payload.stages : st.stageDict,
            tagDict: Array.isArray(frame.payload.tags) ? frame.payload.tags : st.tagDict,
            langDict: Array.isArray(frame.payload.languages) ? frame.payload.languages : st.langDict,
            eventTick: st.eventTick + 1,
            inboxSyncTick: st.inboxSyncTick + 1,
          }));
        } else if (frame.type === 'settings.updated') {
          set((st) => ({
            enableSandboxSim:
              typeof frame.payload?.enable_sandbox_sim === 'boolean'
                ? frame.payload.enable_sandbox_sim
                : st.enableSandboxSim,
            eventTick: st.eventTick + 1,
            inboxSyncTick: st.inboxSyncTick + 1,
          }));
          get().refreshMe();
        } else if (frame.type === 'contact.followup' && frame.payload) {
          set((st) => ({ eventTick: st.eventTick + 1 }));
          const fu = frame.payload.follow_up;
          const contactId = Number(frame.payload.contact_id || fu?.contact_id || 0);
          const contactName = String(frame.payload.contact_name || '客户');
          if (fu && fu.entry_type === 'whisper' && fu.id > 0 && !notifiedFollowUpIds.has(fu.id)) {
            notifiedFollowUpIds.add(fu.id);
            const currentUser = get().user;
            if (currentUser && fu.author_user_id === currentUser.id) {
              get().markWhisperRead(contactId, fu.id);
            } else if (currentUser && contactId > 0) {
              toast.whisper({
                title: `${fu.author_name || '团队成员'} 在「${contactName}」留下了内部批注`,
                subtitle: fu.content,
                actionLabel: '立即查看',
                onAction: () => {
                  get().markWhisperRead(contactId, fu.id);
                  get().openContactInInbox(contactId);
                },
              });
            }
          }
        } else if (
          frame.type === 'message.new' ||
          frame.type === 'message.ack' ||
          frame.type === 'message.translated' ||
          frame.type === 'message.media_ready' ||
          frame.type === 'message.reaction' ||
          frame.type === 'history.synced' ||
          frame.type === 'contact.avatar' ||
          frame.type === 'contact.read' ||
          frame.type === 'notifier.updated'
        ) {
          // Handled incrementally via subscribeWSEvents without full inbox re-fetch
          set((st) => ({ eventTick: st.eventTick + 1 }));
        } else {
          set((st) => ({
            eventTick: st.eventTick + 1,
            inboxSyncTick: st.inboxSyncTick + 1,
          }));
          if (frame.type === 'channel.updated' || frame.type === 'user.updated') {
            get().refreshMe();
          }
        }
      } catch {
        // ignore malformed frame
      }
    };
    ws.onclose = () => {
      if (wsInstance === ws) {
        wsInstance = null;
        set({ wsConnected: false });
      }
      if (!wsManualClose && getStoredToken()) {
        scheduleWSReconnect(() => useAppStore.getState().connectWS());
      }
    };
    ws.onerror = () => {
      if (wsInstance === ws) {
        set({ wsConnected: false });
      }
    };
  },
}));
