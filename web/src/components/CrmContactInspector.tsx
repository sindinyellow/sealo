import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  ArrowLeft,
  ArrowRight,
  Ban,
  Check,
  ChevronDown,
  ChevronRight,
  ChevronUp,
  Clock,
  Copy,
  Download,
  ExternalLink,
  Eye,
  FileText,
  Film,
  Languages,
  Lock,
  MessageSquare,
  MoreHorizontal,
  Music,
  Pencil,
  Plus,
  Search,
  Send,
  ShieldAlert,
  StickyNote,
  Tag,
  Trash2,
  X,
} from 'lucide-react';
import {
  buildMediaURL,
  ContactFollowUp,
  ContactIdentity,
  ContactItem,
  QualStatus,
  TimelineMessage,
  User,
} from '../lib/api';
import { formatCountryNameZh } from '../lib/country';
import {
  getColorMeta,
  LangDictItem,
  OUTBOUND_LANG_RAW,
  StageDictItem,
  TagDictItem,
} from '../lib/dictionary';
import { Avatar, Badge, SelectField } from './ui/Primitives';
import { toast } from './ui/Toast';

export type InspectorTab = 'overview' | 'followups' | 'messages';
export type FollowUpFilter = 'all' | 'manual' | 'whisper' | 'system';

export function normalizeCrmQual(raw?: string): QualStatus {
  const v = (raw || '').trim().toLowerCase();
  if (v === 'key') return 'key';
  if (v === 'valid') return 'valid';
  if (v === 'nurture' || v === 'pending') return 'nurture';
  if (v === 'invalid') return 'invalid';
  return 'unprocessed';
}

export const CRM_QUAL_META: Record<
  QualStatus,
  { label: string; badgeClass: string; activeBtnClass: string }
> = {
  key: {
    label: '重点',
    badgeClass:
      'bg-rose-50 text-rose-700 border-rose-200 dark:bg-rose-950/50 dark:text-rose-300 dark:border-rose-800/70',
    activeBtnClass: 'bg-rose-600 text-white border-rose-600 shadow-sm',
  },
  valid: {
    label: '有效',
    badgeClass:
      'bg-emerald-50 text-emerald-700 border-emerald-200 dark:bg-emerald-950/50 dark:text-emerald-300 dark:border-emerald-800/70',
    activeBtnClass: 'bg-emerald-600 text-white border-emerald-600 shadow-sm',
  },
  nurture: {
    label: '待培育',
    badgeClass:
      'bg-amber-50 text-amber-700 border-amber-200 dark:bg-amber-950/50 dark:text-amber-300 dark:border-amber-800/70',
    activeBtnClass: 'bg-amber-500 text-white border-amber-500 shadow-sm',
  },
  unprocessed: {
    label: '未定级',
    badgeClass:
      'bg-slate-100 text-slate-700 border-slate-200 dark:bg-slate-800/70 dark:text-slate-300 dark:border-slate-700',
    activeBtnClass: 'bg-slate-700 text-white border-slate-700 shadow-sm',
  },
  invalid: {
    label: '无效',
    badgeClass:
      'bg-slate-100 text-slate-500 border-slate-200 dark:bg-slate-800/80 dark:text-slate-400 dark:border-slate-700',
    activeBtnClass: 'bg-slate-600 text-white border-slate-600 shadow-sm',
  },
};

export function formatDateTimeShort(iso?: string): string {
  if (!iso) return '';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  const now = new Date();
  const sameDay =
    d.getFullYear() === now.getFullYear() &&
    d.getMonth() === now.getMonth() &&
    d.getDate() === now.getDate();
  const hh = String(d.getHours()).padStart(2, '0');
  const mm = String(d.getMinutes()).padStart(2, '0');
  if (sameDay) return `今天 ${hh}:${mm}`;
  return `${String(d.getMonth() + 1).padStart(2, '0')}/${String(d.getDate()).padStart(2, '0')} ${hh}:${mm}`;
}

function formatCustomerLocalTime(tz?: string): {
  timeStr: string;
  isWorkHours: boolean;
  statusLabel: string;
  timezone: string;
} | null {
  const safeTZ = (tz || '').trim();
  if (!safeTZ) return null;
  try {
    const parts = new Intl.DateTimeFormat('en-US', {
      timeZone: safeTZ,
      hour: '2-digit',
      minute: '2-digit',
      hour12: false,
    }).formatToParts(new Date());
    const hour = Number(parts.find((p) => p.type === 'hour')?.value || 0) % 24;
    const minute = parts.find((p) => p.type === 'minute')?.value || '00';
    const hh = String(hour).padStart(2, '0');
    const isWorkHours = hour >= 8 && hour < 21;
    return {
      timeStr: `${hh}:${minute}`,
      isWorkHours,
      statusLabel: isWorkHours ? '工作时段' : '休息时段',
      timezone: safeTZ,
    };
  } catch {
    return null;
  }
}

export interface CrmContactInspectorProps {
  contact: ContactItem;
  loading: boolean;
  identities: ContactIdentity[];
  followUps: ContactFollowUp[];
  messages: TimelineMessage[];
  hasSharedMain: boolean;
  hasPrivateChannel: boolean;
  hasWabaApi: boolean;
  teamUsers: User[];
  stageDict: StageDictItem[];
  tagDict: TagDictItem[];
  langDict: LangDictItem[];
  poolBusy: boolean;
  currentIndex: number;
  totalCount: number;
  disableHotkeys?: boolean;
  onNavigatePrev: () => void;
  onNavigateNext: () => void;
  onClose: () => void;
  onOpenInInbox: (contactId: number) => void;
  onRemoveFromCrm: (contact: ContactItem) => void;
  onPatch: (
    contactId: number,
    payload: Record<string, any>,
    opts?: { successMsg?: string; silent?: boolean }
  ) => Promise<boolean>;
  onTransferOwner: (contactId: number, targetUserId: number | null) => Promise<void>;
  onMovePool: (
    contactId: number,
    targetPool: 'pool_unassigned' | 'pool_key' | 'pool_valid' | 'pool_nurture' | 'pool_invalid'
  ) => Promise<void>;
  onSubmitFollowUp: (
    contactId: number,
    content: string,
    entryType: 'manual' | 'whisper'
  ) => Promise<boolean>;
  onOpenDictModal: (tab: 'stages' | 'tags' | 'languages') => void;
  onPreviewImage: (url: string) => void;
}

export const CrmContactInspector: React.FC<CrmContactInspectorProps> = React.memo(
  ({
    contact,
    loading,
    identities,
    followUps,
    messages,
    hasSharedMain,
    hasPrivateChannel,
    hasWabaApi,
    teamUsers,
    stageDict,
    tagDict,
    langDict,
    poolBusy,
    currentIndex,
    totalCount,
    disableHotkeys,
    onNavigatePrev,
    onNavigateNext,
    onClose,
    onOpenInInbox,
    onRemoveFromCrm,
    onPatch,
    onTransferOwner,
    onMovePool,
    onSubmitFollowUp,
    onOpenDictModal,
    onPreviewImage,
  }) => {
    const [activeTab, setActiveTab] = useState<InspectorTab>('overview');
    const [mediaLoadFailedIds, setMediaLoadFailedIds] = useState<Record<number, boolean>>({});

    const switchTab = (next: InspectorTab) => {
      if (activeTab === 'overview' && next !== 'overview') {
        void flushNotes();
      }
      setActiveTab(next);
    };

    // Top bar more menu
    const [moreMenuOpen, setMoreMenuOpen] = useState(false);
    const moreMenuRef = useRef<HTMLDivElement | null>(null);

    // Inline name edit
    const [editingName, setEditingName] = useState(false);
    const [nameDraft, setNameDraft] = useState(contact.display_name || '');
    const editingNameContactIdRef = useRef<number>(contact.id);

    // Inline email edit
    const [editingEmail, setEditingEmail] = useState(false);
    const [emailDraft, setEmailDraft] = useState(contact.email || '');
    const editingEmailContactIdRef = useRef<number>(contact.id);

    // Collapsible technical JID identities (default collapsed)
    const [identitiesOpen, setIdentitiesOpen] = useState(false);

    // Tag picker popover
    const [tagPickerOpen, setTagPickerOpen] = useState(false);
    const [tagSearch, setTagSearch] = useState('');
    const tagPickerRef = useRef<HTMLDivElement | null>(null);

    // Debounced auto-save notes with cross-contact & unmount flush safety
    const [notesDraft, setNotesDraft] = useState(contact.notes || '');
    const [notesSaveState, setNotesSaveState] = useState<'idle' | 'saving' | 'saved'>('idle');
    const notesTimerRef = useRef<number | null>(null);
    const notesStateRef = useRef<{
      contactId: number;
      value: string;
      lastPersisted: string;
      dirty: boolean;
    }>({
      contactId: contact.id,
      value: contact.notes || '',
      lastPersisted: contact.notes || '',
      dirty: false,
    });
    const onPatchRef = useRef(onPatch);
    onPatchRef.current = onPatch;

    // Follow-up tab state
    const [followUpType, setFollowUpType] = useState<'manual' | 'whisper'>('manual');
    const [followUpText, setFollowUpText] = useState('');
    const [followUpFilter, setFollowUpFilter] = useState<FollowUpFilter>('manual');
    const [followUpSubmitting, setFollowUpSubmitting] = useState(false);

    // Messages snapshot scroll container
    const msgScrollRef = useRef<HTMLDivElement | null>(null);

    const flushNotes = useCallback(async () => {
      if (notesTimerRef.current) {
        window.clearTimeout(notesTimerRef.current);
        notesTimerRef.current = null;
      }
      const snap = notesStateRef.current;
      if (!snap.dirty || snap.value === snap.lastPersisted) {
        return;
      }
      const targetId = snap.contactId;
      const val = snap.value;
      snap.dirty = false;
      snap.lastPersisted = val;
      setNotesSaveState('saving');
      const ok = await onPatchRef.current(targetId, { notes: val }, { silent: true });
      if (notesStateRef.current.contactId === targetId) {
        if (ok) {
          setNotesSaveState('saved');
        } else {
          notesStateRef.current.dirty = true;
          setNotesSaveState('idle');
        }
      }
    }, []);

    // Reset transient drafts when switching contacts, flushing any pending notes for previous contact
    useEffect(() => {
      setEditingName(false);
      setNameDraft(contact.display_name || '');
      editingNameContactIdRef.current = contact.id;

      setEditingEmail(false);
      setEmailDraft(contact.email || '');
      editingEmailContactIdRef.current = contact.id;

      setIdentitiesOpen(false);
      setTagPickerOpen(false);
      setTagSearch('');
      setMoreMenuOpen(false);

      notesStateRef.current = {
        contactId: contact.id,
        value: contact.notes || '',
        lastPersisted: contact.notes || '',
        dirty: false,
      };
      setNotesDraft(contact.notes || '');
      setNotesSaveState('idle');

      return () => {
        void flushNotes();
      };
      // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [contact.id, flushNotes]);

    // Sync external updates for same contact when not actively editing
    useEffect(() => {
      if (!editingName) {
        setNameDraft(contact.display_name || '');
      }
    }, [contact.display_name, editingName]);

    useEffect(() => {
      if (!editingEmail) {
        setEmailDraft(contact.email || '');
      }
    }, [contact.email, editingEmail]);

    useEffect(() => {
      if (notesStateRef.current.contactId === contact.id && !notesStateRef.current.dirty) {
        const incoming = contact.notes || '';
        notesStateRef.current.value = incoming;
        notesStateRef.current.lastPersisted = incoming;
        setNotesDraft(incoming);
      }
    }, [contact.id, contact.notes]);

    // Close popovers on outside click
    useEffect(() => {
      if (!moreMenuOpen && !tagPickerOpen) return;
      const onDown = (e: MouseEvent) => {
        const target = e.target as Node;
        if (moreMenuOpen && moreMenuRef.current && !moreMenuRef.current.contains(target)) {
          setMoreMenuOpen(false);
        }
        if (tagPickerOpen && tagPickerRef.current && !tagPickerRef.current.contains(target)) {
          setTagPickerOpen(false);
        }
      };
      document.addEventListener('mousedown', onDown);
      return () => document.removeEventListener('mousedown', onDown);
    }, [moreMenuOpen, tagPickerOpen]);

    // Keyboard shortcuts: ArrowUp/ArrowDown navigate contacts, Escape closes popovers or inspector
    useEffect(() => {
      if (disableHotkeys) return;
      const onKeyDown = (e: KeyboardEvent) => {
        const target = e.target as HTMLElement | null;
        const tagName = target?.tagName || '';
        const isTyping =
          tagName === 'INPUT' ||
          tagName === 'TEXTAREA' ||
          tagName === 'SELECT' ||
          Boolean(target?.isContentEditable);

        if (e.key === 'Escape') {
          if (tagPickerOpen) {
            setTagPickerOpen(false);
            return;
          }
          if (moreMenuOpen) {
            setMoreMenuOpen(false);
            return;
          }
          if (!isTyping) {
            onClose();
          }
          return;
        }

        if (isTyping) return;
        if (e.key === 'ArrowUp') {
          if (currentIndex > 0) {
            e.preventDefault();
            onNavigatePrev();
          }
        } else if (e.key === 'ArrowDown') {
          if (currentIndex >= 0 && currentIndex < totalCount - 1) {
            e.preventDefault();
            onNavigateNext();
          }
        }
      };
      window.addEventListener('keydown', onKeyDown);
      return () => window.removeEventListener('keydown', onKeyDown);
    }, [
      disableHotkeys,
      tagPickerOpen,
      moreMenuOpen,
      currentIndex,
      totalCount,
      onNavigatePrev,
      onNavigateNext,
      onClose,
    ]);

    // Scroll message snapshot to latest message when opening or switching contact
    useEffect(() => {
      if (activeTab !== 'messages') return;
      const el = msgScrollRef.current;
      if (!el) return;
      const raf = window.requestAnimationFrame(() => {
        el.scrollTop = el.scrollHeight;
      });
      return () => window.cancelAnimationFrame(raf);
    }, [activeTab, contact.id, messages.length]);

    const copyText = (text: string, label: string) => {
      if (!text.trim()) return;
      if (navigator.clipboard?.writeText) {
        navigator.clipboard
          .writeText(text)
          .then(() => toast.success(`已复制${label}`))
          .catch(() => toast.error('复制失败，请手动选中复制'));
      } else {
        toast.info(text);
      }
    };

    const commitName = async () => {
      const targetId = editingNameContactIdRef.current;
      const trimmed = nameDraft.trim();
      setEditingName(false);
      if (!trimmed || (targetId === contact.id && trimmed === (contact.display_name || '').trim())) {
        setNameDraft(contact.display_name || '');
        return;
      }
      await onPatch(
        targetId,
        { display_name: trimmed },
        { successMsg: '客户名称已更新', silent: true }
      );
    };

    const commitEmail = async () => {
      const targetId = editingEmailContactIdRef.current;
      const trimmed = emailDraft.trim();
      setEditingEmail(false);
      if (targetId === contact.id && trimmed === (contact.email || '').trim()) {
        return;
      }
      await onPatch(
        targetId,
        { email: trimmed },
        { successMsg: trimmed ? '电子邮箱已更新' : '电子邮箱已清空', silent: true }
      );
    };

    const handleNotesChange = (val: string) => {
      setNotesDraft(val);
      notesStateRef.current.value = val;
      const dirty = val !== notesStateRef.current.lastPersisted;
      notesStateRef.current.dirty = dirty;
      setNotesSaveState(dirty ? 'idle' : 'saved');
      if (notesTimerRef.current) {
        window.clearTimeout(notesTimerRef.current);
      }
      if (dirty) {
        notesTimerRef.current = window.setTimeout(() => {
          void flushNotes();
        }, 700);
      }
    };

    const handleToggleTag = async (tagLabel: string) => {
      const current = contact.tags || [];
      const exists = current.includes(tagLabel);
      if (!exists && current.length >= 12) {
        toast.error('单个客户最多挂载 12 个业务标签');
        return;
      }
      const next = exists ? current.filter((t) => t !== tagLabel) : [...current, tagLabel];
      await onPatch(contact.id, { tags: next }, { silent: true });
    };

    const handleFollowUpSubmit = async (e: React.FormEvent) => {
      e.preventDefault();
      const content = followUpText.trim();
      if (!content) return;
      setFollowUpSubmitting(true);
      try {
        const ok = await onSubmitFollowUp(contact.id, content, followUpType);
        if (ok) {
          setFollowUpText('');
          if (followUpFilter !== 'all' && followUpFilter !== followUpType) {
            setFollowUpFilter(followUpType);
          }
        }
      } finally {
        setFollowUpSubmitting(false);
      }
    };

    const qual = normalizeCrmQual(contact.qual_status);
    const qualMeta = CRM_QUAL_META[qual] || CRM_QUAL_META.unprocessed;
    const localTime = useMemo(() => formatCustomerLocalTime(contact.timezone), [contact.timezone]);
    const countryZh = formatCountryNameZh(contact.country_code);

    const stageIdx = stageDict.findIndex((s) => s.key === contact.stage);
    const hasPrevContact = currentIndex > 0;
    const hasNextContact = currentIndex >= 0 && currentIndex < totalCount - 1;

    const filteredTagDict = useMemo(() => {
      const q = tagSearch.trim().toLowerCase();
      if (!q) return tagDict;
      return tagDict.filter((t) => t.label.toLowerCase().includes(q));
    }, [tagDict, tagSearch]);

    const followUpCounts = useMemo(() => {
      let manual = 0;
      let whisper = 0;
      let system = 0;
      for (const fu of followUps) {
        if (fu.entry_type === 'whisper') whisper += 1;
        else if (fu.entry_type === 'system') system += 1;
        else manual += 1;
      }
      return { all: followUps.length, manual, whisper, system };
    }, [followUps]);

    const visibleFollowUps = useMemo(() => {
      if (followUpFilter === 'all') return followUps;
      return followUps.filter((fu) => (fu.entry_type || 'manual') === followUpFilter);
    }, [followUps, followUpFilter]);

    const poolPills = [
      {
        key: 'pool_key' as const,
        label: '重点客户池',
        dot: 'bg-rose-500',
        active: qual === 'key',
      },
      {
        key: 'pool_valid' as const,
        label: '有效跟进池',
        dot: 'bg-emerald-500',
        active: qual === 'valid',
      },
      {
        key: 'pool_nurture' as const,
        label: '待培育池',
        dot: 'bg-amber-500',
        active: qual === 'nurture',
      },
      {
        key: 'pool_invalid' as const,
        label: '无效线索池',
        dot: 'bg-slate-400',
        active: qual === 'invalid',
      },
      {
        key: 'pool_unassigned' as const,
        label: '待分配公海',
        dot: 'bg-amber-400',
        active: !contact.owner_user_id && qual !== 'invalid' && qual !== 'nurture',
      },
    ];

    return (
      <>
        {/* 窄屏退化：轻量点击关闭遮罩（无 backdrop-blur，保证滚动帧率） */}
        <div
          onClick={onClose}
          className="xl:hidden fixed inset-0 z-40 bg-slate-900/25"
          aria-hidden="true"
        />

        {/* 桌面端内联挤压分栏 (480px)，窄屏右滑浮层 */}
        <aside className="fixed inset-y-0 right-0 z-50 w-full max-w-[480px] shadow-xl xl:static xl:inset-auto xl:z-auto xl:w-[480px] xl:shrink-0 xl:shadow-none h-full bg-white dark:bg-[#121826] border-l border-[#E2E8F0] dark:border-[#222B3C] flex flex-col overflow-hidden">
          {/* 顶栏：身份编辑 + 上下切人 + 主按钮 + 更多菜单 */}
          <div className="px-4 py-3 border-b border-[#E2E8F0] dark:border-[#222B3C] bg-[#F8FAFC] dark:bg-[#0D121D] space-y-2 shrink-0">
            <div className="flex items-center justify-between gap-2">
              <div className="flex items-center gap-2.5 min-w-0 flex-1">
                <Avatar
                  name={contact.display_name}
                  src={buildMediaURL(contact.avatar_url)}
                  size="md"
                  onClick={
                    contact.avatar_url
                      ? () => onPreviewImage(buildMediaURL(contact.avatar_url))
                      : undefined
                  }
                />
                <div className="min-w-0 flex-1">
                  <div className="flex items-center gap-1.5 min-w-0">
                    {editingName ? (
                      <input
                        type="text"
                        autoFocus
                        value={nameDraft}
                        onChange={(e) => setNameDraft(e.target.value)}
                        onBlur={() => void commitName()}
                        onKeyDown={(e) => {
                          if (e.key === 'Enter') {
                            e.preventDefault();
                            void commitName();
                          } else if (e.key === 'Escape') {
                            e.stopPropagation();
                            setEditingName(false);
                            setNameDraft(contact.display_name || '');
                          }
                        }}
                        className="ui-input !h-7 !px-2 !text-[13.5px] font-bold flex-1 min-w-0"
                      />
                    ) : (
                      <button
                        type="button"
                        onClick={() => {
                          editingNameContactIdRef.current = contact.id;
                          setNameDraft(contact.display_name || '');
                          setEditingName(true);
                        }}
                        title="点击修改客户名称"
                        className="group/name inline-flex items-center gap-1 min-w-0 max-w-full text-left rounded px-1 -ml-1 py-0.5 hover:bg-[#E2E8F0]/60 dark:hover:bg-[#1E293B] transition-colors"
                      >
                        <span className="text-[14.5px] font-bold text-[#0F172A] dark:text-white truncate">
                          {contact.display_name}
                        </span>
                        <Pencil className="w-3 h-3 text-[#94A3B8] opacity-0 group-hover/name:opacity-100 shrink-0 transition-opacity" />
                      </button>
                    )}
                    <span
                      className={`px-1.5 py-0.5 rounded border text-[10.5px] font-semibold shrink-0 ${qualMeta.badgeClass}`}
                    >
                      {qualMeta.label}
                    </span>
                  </div>
                </div>
              </div>

              <div className="flex items-center gap-1 shrink-0">
                {/* 上一位 / 下一位巡检导航 */}
                <div className="inline-flex items-center rounded-lg border border-[#E2E8F0] dark:border-[#222B3C] bg-white dark:bg-[#121826] p-0.5 mr-0.5">
                  <button
                    type="button"
                    disabled={!hasPrevContact}
                    onClick={onNavigatePrev}
                    title="上一位客户 (键盘 ↑)"
                    className="p-1 rounded text-[#475569] dark:text-[#94A3B8] hover:bg-[#F1F5F9] dark:hover:bg-[#1E293B] disabled:opacity-35 disabled:pointer-events-none transition-colors"
                  >
                    <ChevronUp className="w-3.5 h-3.5" />
                  </button>
                  {totalCount > 0 && currentIndex >= 0 && (
                    <span className="px-1 text-[10.5px] font-mono text-[#64748B] dark:text-[#94A3B8] select-none">
                      {currentIndex + 1}/{totalCount}
                    </span>
                  )}
                  <button
                    type="button"
                    disabled={!hasNextContact}
                    onClick={onNavigateNext}
                    title="下一位客户 (键盘 ↓)"
                    className="p-1 rounded text-[#475569] dark:text-[#94A3B8] hover:bg-[#F1F5F9] dark:hover:bg-[#1E293B] disabled:opacity-35 disabled:pointer-events-none transition-colors"
                  >
                    <ChevronDown className="w-3.5 h-3.5" />
                  </button>
                </div>

                {/* 主行动按钮 */}
                <button
                  type="button"
                  onClick={() => onOpenInInbox(contact.id)}
                  className="ui-btn-primary !h-[30px] !px-2.5 !text-xs"
                >
                  <MessageSquare className="w-3.5 h-3.5" />
                  <span>去收件箱</span>
                </button>

                {/* 更多菜单（隔离移出档案库等危险操作） */}
                <div ref={moreMenuRef} className="relative">
                  <button
                    type="button"
                    onClick={() => setMoreMenuOpen((v) => !v)}
                    title="更多档案操作"
                    className="p-1.5 rounded-lg text-[#64748B] hover:text-[#0F172A] dark:hover:text-white hover:bg-[#E2E8F0]/60 dark:hover:bg-[#1E293B] transition-colors"
                  >
                    <MoreHorizontal className="w-4 h-4" />
                  </button>
                  {moreMenuOpen && (
                    <div className="absolute right-0 mt-1 w-44 rounded-xl border border-[#E2E8F0] dark:border-[#283347] bg-white dark:bg-[#151C2C] shadow-lg py-1 z-30 text-xs">
                      {contact.primary_phone && (
                        <button
                          type="button"
                          onClick={() => {
                            setMoreMenuOpen(false);
                            copyText(contact.primary_phone, '客户手机号');
                          }}
                          className="w-full px-3 py-1.5 text-left text-[#334155] dark:text-[#E2E8F0] hover:bg-[#F8FAFC] dark:hover:bg-[#1E293B] flex items-center gap-2 transition-colors"
                        >
                          <Copy className="w-3.5 h-3.5 text-[#64748B]" />
                          <span>复制客户手机号</span>
                        </button>
                      )}
                      {contact.email && (
                        <button
                          type="button"
                          onClick={() => {
                            setMoreMenuOpen(false);
                            copyText(contact.email, '客户邮箱');
                          }}
                          className="w-full px-3 py-1.5 text-left text-[#334155] dark:text-[#E2E8F0] hover:bg-[#F8FAFC] dark:hover:bg-[#1E293B] flex items-center gap-2 transition-colors"
                        >
                          <Copy className="w-3.5 h-3.5 text-[#64748B]" />
                          <span>复制电子邮箱</span>
                        </button>
                      )}
                      <div className="my-1 border-t border-[#E2E8F0] dark:border-[#222B3C]" />
                      <button
                        type="button"
                        onClick={() => {
                          setMoreMenuOpen(false);
                          onRemoveFromCrm(contact);
                        }}
                        className="w-full px-3 py-1.5 text-left text-rose-600 dark:text-rose-400 hover:bg-rose-50 dark:hover:bg-rose-950/35 flex items-center gap-2 font-medium transition-colors"
                      >
                        <Trash2 className="w-3.5 h-3.5" />
                        <span>移出客户档案库</span>
                      </button>
                    </div>
                  )}
                </div>

                {/* 关闭 */}
                <button
                  type="button"
                  onClick={onClose}
                  title="关闭档案栏 (Esc)"
                  className="p-1.5 rounded-lg text-[#64748B] hover:text-[#0F172A] dark:hover:text-white hover:bg-[#E2E8F0]/60 dark:hover:bg-[#1E293B] transition-colors"
                >
                  <X className="w-4 h-4" />
                </button>
              </div>
            </div>

            {/* 第二行元信息条：手机号一键复制 + 国家 + 当地时间（不截断） */}
            <div className="flex flex-wrap items-center gap-x-2.5 gap-y-1 text-[11.5px] text-[#64748B] dark:text-[#94A3B8]">
              {contact.primary_phone ? (
                <button
                  type="button"
                  onClick={() => copyText(contact.primary_phone, '客户手机号')}
                  title="点击复制手机号"
                  className="inline-flex items-center gap-1 font-mono text-[#334155] dark:text-[#CBD5E1] hover:text-[#2563EB] dark:hover:text-[#60A5FA] transition-colors"
                >
                  <span>{contact.primary_phone}</span>
                  <Copy className="w-3 h-3 opacity-70" />
                </button>
              ) : (
                <span className="font-mono">未登记手机号</span>
              )}

              {countryZh && (
                <>
                  <span className="text-[#CBD5E1] dark:text-[#334155]">·</span>
                  <span>{countryZh}</span>
                </>
              )}

              {localTime && (
                <>
                  <span className="text-[#CBD5E1] dark:text-[#334155]">·</span>
                  <span
                    title={`时区：${localTime.timezone}`}
                    className="inline-flex items-center gap-1 text-[#334155] dark:text-[#CBD5E1]"
                  >
                    <span
                      className={`w-1.5 h-1.5 rounded-full shrink-0 ${
                        localTime.isWorkHours ? 'bg-emerald-500' : 'bg-amber-500'
                      }`}
                    />
                    <span className="font-mono">
                      当地 {localTime.timeStr} · {localTime.statusLabel}
                    </span>
                  </span>
                </>
              )}

              {loading && (
                <span className="ml-auto text-[11px] text-[#2563EB] dark:text-[#60A5FA]">
                  同步中...
                </span>
              )}
            </div>
          </div>

          {/* 三分 Tab 导航栏 */}
          <div className="px-4 py-2 border-b border-[#E2E8F0] dark:border-[#222B3C] bg-white dark:bg-[#121826] shrink-0">
            <div className="grid grid-cols-3 gap-1 p-1 rounded-lg bg-[#EEF2F6] dark:bg-[#0D121D] border border-[#E2E8F0]/80 dark:border-[#222B3C]">
              {(
                [
                  { key: 'overview' as const, label: '档案概览' },
                  { key: 'followups' as const, label: '跟进与批注', count: followUps.length },
                  { key: 'messages' as const, label: '会话快照', count: messages.length },
                ] as const
              ).map((tab) => {
                const active = activeTab === tab.key;
                return (
                  <button
                    key={tab.key}
                    type="button"
                    onClick={() => switchTab(tab.key)}
                    className={`h-7 rounded-md text-xs inline-flex items-center justify-center gap-1.5 transition-colors px-2 ${
                      active
                        ? 'bg-white dark:bg-[#1E293B] text-[#0F172A] dark:text-white shadow-sm font-semibold'
                        : 'text-[#64748B] dark:text-[#94A3B8] hover:text-[#0F172A] dark:hover:text-white font-medium'
                    }`}
                  >
                    <span>{tab.label}</span>
                    {'count' in tab && tab.count > 0 && (
                      <span
                        className={`px-1.5 rounded-full text-[10.5px] font-mono leading-4 ${
                          active
                            ? 'bg-[#EFF6FF] dark:bg-[#1E3A8A]/60 text-[#2563EB] dark:text-[#60A5FA]'
                            : 'bg-white/80 dark:bg-[#1E293B] text-[#64748B] dark:text-[#94A3B8]'
                        }`}
                      >
                        {tab.count}
                      </span>
                    )}
                  </button>
                );
              })}
            </div>
          </div>

          {/* Tab 1: 档案概览（单层滚动容器） */}
          {activeTab === 'overview' && (
            <div className="flex-1 min-h-0 overflow-y-auto overscroll-contain [transform:translateZ(0)] p-4 space-y-3.5 text-xs">
              {/* 区块 1：跟进定性与阶段调度（紧凑卡片） */}
              <div className="p-3 rounded-xl border border-[#E2E8F0] dark:border-[#222B3C] bg-[#F8FAFC]/80 dark:bg-[#0D121D]/70 space-y-2.5">
                {/* 客户价值分层 */}
                <div className="space-y-1">
                  <div className="text-[11px] font-semibold text-[#64748B] dark:text-[#94A3B8]">
                    客户价值分层
                  </div>
                  <div className="grid grid-cols-5 gap-1.5">
                    {(['key', 'valid', 'nurture', 'unprocessed', 'invalid'] as QualStatus[]).map((q) => {
                      const active = qual === q;
                      const meta = CRM_QUAL_META[q];
                      return (
                        <button
                          key={q}
                          type="button"
                          onClick={() =>
                            void onPatch(
                              contact.id,
                              { qual_status: q },
                              { successMsg: `价值分层已更新为「${meta.label}」` }
                            )
                          }
                          className={`h-7 rounded-lg border text-xs font-semibold transition-colors ${
                            active
                              ? meta.activeBtnClass
                              : 'border-[#E2E8F0] dark:border-[#2A3548] bg-white dark:bg-[#121826] text-[#64748B] dark:text-[#94A3B8] hover:border-[#94A3B8]'
                          }`}
                        >
                          {meta.label}
                        </button>
                      );
                    })}
                  </div>
                </div>

                {/* 漏斗阶段：单行下拉 + 前后步进 */}
                <div className="space-y-1">
                  <div className="text-[11px] font-semibold text-[#64748B] dark:text-[#94A3B8]">
                    漏斗阶段（对齐业务字典）
                  </div>
                  <div className="flex items-center gap-1.5">
                    <button
                      type="button"
                      disabled={stageIdx <= 0}
                      title="退回上一阶段"
                      onClick={() => {
                        if (stageIdx > 0) {
                          const target = stageDict[stageIdx - 1];
                          void onPatch(
                            contact.id,
                            { stage: target.key },
                            { successMsg: `阶段已调整为「${target.label}」` }
                          );
                        }
                      }}
                      className="h-8 w-8 shrink-0 rounded-lg border border-[#CBD5E1]/90 dark:border-[#2A3548] bg-white dark:bg-[#121826] text-[#475569] dark:text-[#CBD5E1] hover:bg-[#F1F5F9] dark:hover:bg-[#1E293B] disabled:opacity-35 disabled:pointer-events-none flex items-center justify-center transition-colors"
                    >
                      <ArrowLeft className="w-3.5 h-3.5" />
                    </button>
                    <div className="flex-1 min-w-0">
                      <SelectField
                        compact
                        value={contact.stage}
                        onChange={(e) => {
                          const nextStage = e.target.value;
                          const label =
                            stageDict.find((s) => s.key === nextStage)?.label || nextStage;
                          void onPatch(
                            contact.id,
                            { stage: nextStage },
                            { successMsg: `阶段已切换为「${label}」` }
                          );
                        }}
                      >
                        {stageDict.map((st) => (
                          <option key={st.key} value={st.key}>
                            {st.label}
                          </option>
                        ))}
                      </SelectField>
                    </div>
                    <button
                      type="button"
                      disabled={stageIdx < 0 || stageIdx >= stageDict.length - 1}
                      title="推进下一阶段"
                      onClick={() => {
                        if (stageIdx >= 0 && stageIdx < stageDict.length - 1) {
                          const target = stageDict[stageIdx + 1];
                          void onPatch(
                            contact.id,
                            { stage: target.key },
                            { successMsg: `阶段已推进至「${target.label}」` }
                          );
                        }
                      }}
                      className="h-8 w-8 shrink-0 rounded-lg border border-[#CBD5E1]/90 dark:border-[#2A3548] bg-white dark:bg-[#121826] text-[#475569] dark:text-[#CBD5E1] hover:bg-[#F1F5F9] dark:hover:bg-[#1E293B] disabled:opacity-35 disabled:pointer-events-none flex items-center justify-center transition-colors"
                    >
                      <ArrowRight className="w-3.5 h-3.5" />
                    </button>
                  </div>
                </div>

                {/* 归属坐席与公海快捷流转 */}
                <div className="space-y-1.5">
                  <div className="text-[11px] font-semibold text-[#64748B] dark:text-[#94A3B8]">
                    归属坐席与流转池调度
                  </div>
                  <div className="flex items-center gap-1.5">
                    <div className="flex-1 min-w-0">
                      <SelectField
                        compact
                        disabled={poolBusy}
                        value={contact.owner_user_id ? String(contact.owner_user_id) : 'pool'}
                        onChange={(e) => {
                          const val = e.target.value;
                          void onTransferOwner(contact.id, val === 'pool' ? null : Number(val));
                        }}
                      >
                        <option value="pool">公海待分配（无负责人）</option>
                        {teamUsers.map((u) => (
                          <option key={u.id} value={String(u.id)}>
                            {u.display_name} ({u.role === 'admin' ? '管理员' : '坐席'})
                          </option>
                        ))}
                      </SelectField>
                    </div>
                    {contact.owner_user_id && (
                      <button
                        type="button"
                        disabled={poolBusy}
                        onClick={() => void onTransferOwner(contact.id, null)}
                        className="h-8 px-2.5 shrink-0 rounded-lg border border-amber-300 bg-amber-50 text-amber-700 hover:bg-amber-100 dark:border-amber-800 dark:bg-amber-950/40 dark:text-amber-300 font-medium transition-colors"
                      >
                        退回公海
                      </button>
                    )}
                  </div>

                  <div className="flex flex-wrap gap-1.5 pt-0.5">
                    {poolPills.map((p) => (
                      <button
                        key={p.key}
                        type="button"
                        disabled={poolBusy}
                        onClick={() => void onMovePool(contact.id, p.key)}
                        className={`h-7 px-2.5 rounded-lg border text-[11px] font-medium inline-flex items-center justify-center gap-1 transition-colors ${
                          p.active
                            ? 'bg-[#EFF6FF] dark:bg-[#1E3A8A]/35 border-[#93C5FD] dark:border-[#1E40AF] text-[#2563EB] dark:text-[#93C5FD]'
                            : 'border-[#E2E8F0] dark:border-[#2A3548] bg-white dark:bg-[#121826] text-[#475569] dark:text-[#94A3B8] hover:border-[#94A3B8]'
                        }`}
                      >
                        <span className={`w-1.5 h-1.5 rounded-full shrink-0 ${p.dot}`} />
                        <span className="truncate">{p.label}</span>
                      </button>
                    ))}
                  </div>
                </div>
              </div>

              {/* 区块 2：联系信息与语言偏好（原地编辑，零保存按钮） */}
              <div className="grid grid-cols-2 gap-2.5">
                <div className="space-y-1">
                  <div className="text-[11px] font-semibold text-[#64748B] dark:text-[#94A3B8]">
                    电子邮箱
                  </div>
                  {editingEmail ? (
                    <input
                      type="email"
                      autoFocus
                      value={emailDraft}
                      onChange={(e) => setEmailDraft(e.target.value)}
                      onBlur={() => void commitEmail()}
                      onKeyDown={(e) => {
                        if (e.key === 'Enter') {
                          e.preventDefault();
                          void commitEmail();
                        } else if (e.key === 'Escape') {
                          e.stopPropagation();
                          setEditingEmail(false);
                          setEmailDraft(contact.email || '');
                        }
                      }}
                      placeholder="buyer@company.com"
                      className="ui-input !h-8 !px-2.5 !text-xs w-full"
                    />
                  ) : (
                    <div className="h-8 px-2.5 rounded-lg border border-[#E2E8F0] dark:border-[#2A3548] bg-white dark:bg-[#0D121D] flex items-center justify-between gap-1.5">
                      <button
                        type="button"
                        onClick={() => {
                          editingEmailContactIdRef.current = contact.id;
                          setEmailDraft(contact.email || '');
                          setEditingEmail(true);
                        }}
                        title="点击编辑客户邮箱"
                        className="flex-1 min-w-0 text-left truncate hover:text-[#2563EB] dark:hover:text-[#60A5FA] transition-colors"
                      >
                        {contact.email ? (
                          <span className="text-[#0F172A] dark:text-[#F1F5F9]">{contact.email}</span>
                        ) : (
                          <span className="text-[#94A3B8]">点击补充邮箱...</span>
                        )}
                      </button>
                      {contact.email && (
                        <button
                          type="button"
                          onClick={(e) => {
                            e.stopPropagation();
                            copyText(contact.email, '客户邮箱');
                          }}
                          title="复制邮箱"
                          className="p-0.5 text-[#94A3B8] hover:text-[#2563EB] shrink-0 transition-colors"
                        >
                          <Copy className="w-3 h-3" />
                        </button>
                      )}
                    </div>
                  )}
                </div>

                <div className="space-y-1">
                  <div className="text-[11px] font-semibold text-[#64748B] dark:text-[#94A3B8] flex items-center gap-1">
                    <Languages className="w-3 h-3 text-[#2563EB]" />
                    <span>外发翻译语言</span>
                  </div>
                  <SelectField
                    compact
                    value={contact.preferred_lang || ''}
                    onChange={(e) =>
                      void onPatch(
                        contact.id,
                        { preferred_lang: e.target.value },
                        { successMsg: '客户语言偏好已更新', silent: true }
                      )
                    }
                  >
                    <option value="">自动识别（按区号/默认）</option>
                    <option value={OUTBOUND_LANG_RAW}>原文直发（不自动翻译）</option>
                    {langDict.map((ld) => (
                      <option key={ld.code} value={ld.code}>
                        {ld.label} ({ld.code})
                      </option>
                    ))}
                  </SelectField>
                </div>
              </div>

              {/* 区块 3：多通道沉淀态（底层通道标识默认折叠） */}
              <div className="p-3 rounded-xl border border-[#E2E8F0] dark:border-[#222B3C] bg-[#F8FAFC]/80 dark:bg-[#0D121D]/70 space-y-2">
                <div className="flex items-center justify-between gap-2">
                  <span className="font-semibold text-[#0F172A] dark:text-white flex items-center gap-1.5">
                    <ShieldAlert className="w-3.5 h-3.5 text-[#2563EB]" />
                    <span>多通道沉淀态</span>
                  </span>
                  {hasSharedMain && !hasPrivateChannel ? (
                    <Badge variant="amber">待引流个人私号</Badge>
                  ) : (
                    <Badge variant="emerald">多通道或预建档正常</Badge>
                  )}
                </div>

                <div className="grid grid-cols-3 gap-1.5">
                  <div className="px-2 py-1.5 rounded-lg bg-white dark:bg-[#121826] border border-[#E2E8F0] dark:border-[#222B3C] flex items-center justify-between gap-1">
                    <span className="text-[#475569] dark:text-[#94A3B8]">主号</span>
                    <Badge variant={hasSharedMain ? 'blue' : 'neutral'} className="!px-1.5 !py-0 !text-[11px]">
                      {hasSharedMain ? '已关联' : '未进线'}
                    </Badge>
                  </div>
                  <div className="px-2 py-1.5 rounded-lg bg-white dark:bg-[#121826] border border-[#E2E8F0] dark:border-[#222B3C] flex items-center justify-between gap-1">
                    <span className="text-[#475569] dark:text-[#94A3B8]">私号</span>
                    <Badge variant={hasPrivateChannel ? 'emerald' : 'amber'} className="!px-1.5 !py-0 !text-[11px]">
                      {hasPrivateChannel ? '已沉淀' : '未关联'}
                    </Badge>
                  </div>
                  <div className="px-2 py-1.5 rounded-lg bg-white dark:bg-[#121826] border border-[#E2E8F0] dark:border-[#222B3C] flex items-center justify-between gap-1">
                    <span className="text-[#475569] dark:text-[#94A3B8]">Cloud API</span>
                    <Badge variant={hasWabaApi ? 'emerald' : 'neutral'} className="!px-1.5 !py-0 !text-[11px]">
                      {hasWabaApi ? '有记录' : '无'}
                    </Badge>
                  </div>
                </div>

                {identities.length > 0 && (
                  <div className="pt-0.5">
                    <button
                      type="button"
                      onClick={() => setIdentitiesOpen((v) => !v)}
                      className="inline-flex items-center gap-1 text-[11px] font-medium text-[#64748B] hover:text-[#0F172A] dark:hover:text-white transition-colors"
                    >
                      {identitiesOpen ? (
                        <ChevronDown className="w-3 h-3" />
                      ) : (
                        <ChevronRight className="w-3 h-3" />
                      )}
                      <span>底层通道标识 ({identities.length})</span>
                    </button>
                    {identitiesOpen && (
                      <div className="mt-1.5 space-y-1 pl-2 border-l-2 border-[#E2E8F0] dark:border-[#222B3C]">
                        {identities.map((idn) =>
                          idn.id_value.includes('*') ? (
                            <div
                              key={idn.id}
                              className="w-full text-left font-mono text-[11px] text-[#64748B] dark:text-[#94A3B8] truncate block"
                            >
                              [{idn.id_type}] {idn.id_value}
                              {idn.extra ? ` (${idn.extra})` : ''}
                            </div>
                          ) : (
                            <button
                              key={idn.id}
                              type="button"
                              onClick={() => copyText(idn.id_value, '通道标识')}
                              title="点击复制通道标识"
                              className="w-full text-left font-mono text-[11px] text-[#64748B] dark:text-[#94A3B8] hover:text-[#2563EB] truncate block transition-colors"
                            >
                              [{idn.id_type}] {idn.id_value}
                              {idn.extra ? ` (${idn.extra})` : ''}
                            </button>
                          )
                        )}
                      </div>
                    )}
                  </div>
                )}
              </div>

              {/* 区块 4：业务标签（仅展示已贴标签 + 搜索选择浮层） */}
              <div ref={tagPickerRef} className="relative space-y-1.5">
                <div className="flex items-center justify-between gap-2">
                  <span className="font-semibold text-[#0F172A] dark:text-white flex items-center gap-1.5">
                    <Tag className="w-3.5 h-3.5 text-[#2563EB]" />
                    <span>业务标签 ({(contact.tags || []).length}/12)</span>
                  </span>
                  <div className="flex items-center gap-2.5">
                    <button
                      type="button"
                      onClick={() => {
                        setTagPickerOpen((v) => !v);
                        setTagSearch('');
                      }}
                      className="inline-flex items-center gap-0.5 px-2 py-0.5 rounded-md border border-[#CBD5E1] dark:border-[#2A3548] bg-white dark:bg-[#0D121D] hover:border-[#2563EB] text-[11px] font-medium text-[#2563EB] dark:text-[#60A5FA] transition-colors"
                    >
                      <Plus className="w-3 h-3" />
                      <span>添加标签</span>
                    </button>
                    <button
                      type="button"
                      onClick={() => onOpenDictModal('tags')}
                      className="text-[11px] font-medium text-[#64748B] hover:text-[#2563EB] inline-flex items-center gap-0.5 transition-colors"
                    >
                      <span>管理字典</span>
                      <ExternalLink className="w-3 h-3" />
                    </button>
                  </div>
                </div>

                {/* 仅展示已挂载的标签 */}
                <div className="flex flex-wrap gap-1.5 min-h-[26px]">
                  {(contact.tags || []).length > 0 ? (
                    (contact.tags || []).map((label) => {
                      const dictItem = tagDict.find((t) => t.label === label);
                      const pillCls = getColorMeta(dictItem?.color).pillClass;
                      return (
                        <span
                          key={label}
                          className={`inline-flex items-center gap-1 px-2 py-0.5 rounded-full border text-[11.5px] font-medium ${pillCls}`}
                        >
                          <span>{label}</span>
                          <button
                            type="button"
                            onClick={() => void handleToggleTag(label)}
                            title={`移除「${label}」`}
                            className="hover:opacity-75 transition-opacity"
                          >
                            <X className="w-3 h-3" />
                          </button>
                        </span>
                      );
                    })
                  ) : (
                    <span className="text-[11.5px] text-[#94A3B8] py-0.5">
                      暂未贴标，点击右上角「+ 添加标签」快速挂载
                    </span>
                  )}
                </div>

                {/* 搜索选择标签浮层 */}
                {tagPickerOpen && (
                  <div className="p-2.5 rounded-xl border border-[#CBD5E1] dark:border-[#2A3548] bg-white dark:bg-[#151C2C] shadow-lg space-y-2">
                    <div className="relative">
                      <Search className="w-3.5 h-3.5 text-[#94A3B8] absolute left-2.5 top-1/2 -translate-y-1/2" />
                      <input
                        type="text"
                        autoFocus
                        value={tagSearch}
                        onChange={(e) => setTagSearch(e.target.value)}
                        placeholder="搜索企业标签字典..."
                        className="ui-input !h-[30px] !pl-8 !pr-2.5 !text-xs w-full"
                      />
                    </div>
                    <div className="flex flex-wrap gap-1.5 max-h-36 overflow-y-auto overscroll-contain">
                      {filteredTagDict.length === 0 ? (
                        <div className="w-full py-2 text-center text-[11.5px] text-[#94A3B8]">
                          未匹配到标签
                        </div>
                      ) : (
                        filteredTagDict.map((tg) => {
                          const active = (contact.tags || []).includes(tg.label);
                          return (
                            <button
                              key={tg.label}
                              type="button"
                              onClick={() => void handleToggleTag(tg.label)}
                              className={`px-2 py-0.5 rounded-full border text-[11.5px] font-medium transition-colors inline-flex items-center gap-1 ${
                                active
                                  ? `${getColorMeta(tg.color).pillClass} ring-1 ring-current`
                                  : 'border-[#E2E8F0] dark:border-[#2A3548] bg-[#F8FAFC] dark:bg-[#0D121D] text-[#64748B] dark:text-[#94A3B8] hover:border-[#94A3B8]'
                              }`}
                            >
                              {active ? <Check className="w-3 h-3" /> : <Plus className="w-3 h-3" />}
                              <span>{tg.label}</span>
                            </button>
                          );
                        })
                      )}
                    </div>
                  </div>
                )}
              </div>

              {/* 区块 5：固定备注（700ms 防抖自动保存 + 失焦/切人兜底） */}
              <div className="space-y-1.5">
                <div className="flex items-center justify-between">
                  <span className="font-semibold text-[#0F172A] dark:text-white flex items-center gap-1.5">
                    <StickyNote className="w-3.5 h-3.5 text-[#2563EB]" />
                    <span>固定备注</span>
                  </span>
                  <span
                    className={`text-[11px] ${
                      notesSaveState === 'saving'
                        ? 'text-[#2563EB] dark:text-[#60A5FA]'
                        : notesSaveState === 'saved'
                        ? 'text-emerald-600 dark:text-emerald-400'
                        : 'text-[#94A3B8]'
                    }`}
                  >
                    {notesSaveState === 'saving'
                      ? '保存中...'
                      : notesSaveState === 'saved'
                      ? '已自动保存'
                      : '实时自动保存'}
                  </span>
                </div>
                <textarea
                  rows={3}
                  value={notesDraft}
                  onChange={(e) => handleNotesChange(e.target.value)}
                  onBlur={() => void flushNotes()}
                  placeholder="长期置顶备注：公司名称、采购品类、MOQ、目的港、付款条款等..."
                  className="w-full p-2.5 rounded-lg border border-[#CBD5E1]/90 dark:border-[#2A3548] bg-white dark:bg-[#0D121D] text-xs leading-relaxed text-[#0F172A] dark:text-[#F1F5F9] placeholder:text-[#94A3B8] focus:outline-none focus:border-[#2563EB] transition-colors resize-y"
                />
              </div>
            </div>
          )}

          {/* Tab 2: 跟进与批注（顶部输入固定 + 下方全高单层滚动） */}
          {activeTab === 'followups' && (
            <div className="flex-1 min-h-0 flex flex-col overflow-hidden text-xs">
              <div className="p-3.5 border-b border-[#E2E8F0] dark:border-[#222B3C] bg-[#F8FAFC]/60 dark:bg-[#0D121D]/60 space-y-2.5 shrink-0">
                <form onSubmit={handleFollowUpSubmit} className="space-y-2">
                  <div className="flex items-center justify-between gap-2">
                    <div className="inline-flex items-center p-0.5 rounded-lg bg-[#EEF2F6] dark:bg-[#0D121D] border border-[#E2E8F0] dark:border-[#222B3C]">
                      <button
                        type="button"
                        onClick={() => setFollowUpType('manual')}
                        className={`px-2.5 py-1 rounded-md text-[11.5px] font-medium transition-colors ${
                          followUpType === 'manual'
                            ? 'bg-white dark:bg-[#1E293B] text-[#0F172A] dark:text-white shadow-sm'
                            : 'text-[#64748B] dark:text-[#94A3B8]'
                        }`}
                      >
                        跟进小记
                      </button>
                      <button
                        type="button"
                        onClick={() => setFollowUpType('whisper')}
                        className={`px-2.5 py-1 rounded-md text-[11.5px] font-medium transition-colors ${
                          followUpType === 'whisper'
                            ? 'bg-amber-500 text-white shadow-sm'
                            : 'text-[#64748B] dark:text-[#94A3B8]'
                        }`}
                      >
                        内部批注 (Whisper)
                      </button>
                    </div>
                    <span className="text-[11px] text-[#94A3B8]">
                      {followUpType === 'whisper' ? '实时提醒负责坐席' : '仅内部团队可见'}
                    </span>
                  </div>

                  <div className="flex items-center gap-2">
                    <input
                      type="text"
                      value={followUpText}
                      onChange={(e) => setFollowUpText(e.target.value)}
                      placeholder={
                        followUpType === 'whisper'
                          ? '给负责坐席下达督导批注或协作提示...'
                          : '记录电话/报价/样品跟进进展...'
                      }
                      className={`ui-input !h-[34px] !text-xs flex-1 ${
                        followUpType === 'whisper'
                          ? '!border-amber-300 dark:!border-amber-700 focus:!border-amber-500'
                          : ''
                      }`}
                    />
                    <button
                      type="submit"
                      disabled={followUpSubmitting || !followUpText.trim()}
                      className="ui-btn-primary !h-[34px] !px-3 !text-xs shrink-0"
                    >
                      <Send className="w-3 h-3" />
                      <span>记录</span>
                    </button>
                  </div>
                </form>

                {/* 过滤胶囊 */}
                <div className="flex flex-wrap items-center gap-1.5">
                  {(
                    [
                      { key: 'all' as const, label: '全部', count: followUpCounts.all },
                      { key: 'manual' as const, label: '跟进小记', count: followUpCounts.manual },
                      { key: 'whisper' as const, label: '内部批注', count: followUpCounts.whisper },
                      { key: 'system' as const, label: '系统流转', count: followUpCounts.system },
                    ] as const
                  ).map((item) => (
                    <button
                      key={item.key}
                      type="button"
                      onClick={() => setFollowUpFilter(item.key)}
                      className={`px-2 py-0.5 rounded-full border text-[11px] font-medium transition-colors ${
                        followUpFilter === item.key
                          ? 'bg-[#2563EB] text-white border-[#2563EB]'
                          : 'bg-white dark:bg-[#121826] border-[#E2E8F0] dark:border-[#2A3548] text-[#64748B] dark:text-[#94A3B8] hover:border-[#94A3B8]'
                      }`}
                    >
                      {item.label} ({item.count})
                    </button>
                  ))}
                </div>
              </div>

              <div className="flex-1 min-h-0 overflow-y-auto overscroll-contain [transform:translateZ(0)] p-3.5 space-y-2.5">
                {visibleFollowUps.length === 0 ? (
                  <div className="py-12 text-center text-[#94A3B8] space-y-2.5">
                    <Clock className="w-6 h-6 mx-auto opacity-60" />
                    <div>
                      {followUps.length === 0
                        ? '暂无跟进小记、内部批注或流转日志，可在上方输入框快速记录'
                        : followUpFilter === 'manual'
                        ? '暂无跟进小记，可在上方输入框快速记录'
                        : '当前筛选分类下暂无记录'}
                    </div>
                    {followUps.length > 0 && followUpFilter !== 'all' && (
                      <button
                        type="button"
                        onClick={() => setFollowUpFilter('all')}
                        className="px-3 py-1 rounded-lg border border-[#E2E8F0] dark:border-[#2A3548] bg-white dark:bg-[#192234] text-xs font-medium text-[#2563EB] dark:text-[#60A5FA] hover:border-[#2563EB]/60 transition-colors"
                      >
                        查看全部记录 ({followUpCounts.all})
                      </button>
                    )}
                  </div>
                ) : (
                  visibleFollowUps.map((fu) => {
                    if (fu.entry_type === 'system') {
                      return (
                        <div
                          key={fu.id}
                          className="relative pl-4 py-1 before:content-[''] before:absolute before:left-[5px] before:top-0 before:bottom-0 before:w-px before:bg-[#E2E8F0] dark:before:bg-[#222B3C]"
                        >
                          <span className="absolute left-[2px] top-[8px] w-[7px] h-[7px] rounded-full bg-[#CBD5E1] dark:bg-[#475569] ring-2 ring-white dark:ring-[#121826]" />
                          <p className="text-[11.5px] text-[#64748B] dark:text-[#94A3B8] leading-relaxed whitespace-pre-wrap break-words">
                            {fu.content}
                          </p>
                          <div className="mt-0.5 flex items-center justify-between gap-2 text-[10.5px] text-[#94A3B8] dark:text-[#64748B]">
                            <span className="truncate">
                              {fu.author_name ? `系统流转 · ${fu.author_name}` : '系统流转'}
                            </span>
                            <span className="font-mono shrink-0">
                              {formatDateTimeShort(fu.created_at)}
                            </span>
                          </div>
                        </div>
                      );
                    }

                    const isWhisper = fu.entry_type === 'whisper';
                    return (
                      <div
                        key={fu.id}
                        className={`p-3 rounded-xl border space-y-2 ${
                          isWhisper
                            ? 'border-amber-200/90 bg-amber-50/65 dark:border-amber-800/65 dark:bg-amber-950/30'
                            : 'border-[#E2E8F0] dark:border-[#222B3C] bg-[#F8FAFC]/90 dark:bg-[#0D121D]/90'
                        }`}
                      >
                        <div className="text-[13px] font-medium text-[#0F172A] dark:text-[#F8FAFC] leading-relaxed whitespace-pre-wrap break-words">
                          {fu.content}
                        </div>
                        <div className="flex items-center justify-between gap-2 text-[11px] text-[#94A3B8] dark:text-[#64748B]">
                          <div className="flex items-center gap-1.5 min-w-0">
                            <span
                              className={`inline-flex items-center gap-1 shrink-0 ${
                                isWhisper
                                  ? 'text-amber-700/85 dark:text-amber-400/85 font-medium'
                                  : 'text-[#64748B] dark:text-[#94A3B8]'
                              }`}
                            >
                              {isWhisper ? (
                                <Lock className="w-3 h-3 shrink-0" />
                              ) : (
                                <FileText className="w-3 h-3 opacity-75 shrink-0" />
                              )}
                              <span>{isWhisper ? '内部批注' : '跟进小记'}</span>
                            </span>
                            <span className="opacity-50 shrink-0">·</span>
                            <span className="truncate">
                              {fu.author_name || (isWhisper ? '团队成员' : '业务坐席')}
                            </span>
                          </div>
                          <span className="font-mono shrink-0">
                            {formatDateTimeShort(fu.created_at)}
                          </span>
                        </div>
                      </div>
                    );
                  })
                )}
              </div>
            </div>
          )}

          {/* Tab 3: 会话快照（只读跨通道沟通预览，不清除未读数） */}
          {activeTab === 'messages' && (
            <div className="flex-1 min-h-0 flex flex-col overflow-hidden text-xs">
              <div className="px-3.5 py-2 border-b border-[#E2E8F0] dark:border-[#222B3C] bg-[#F8FAFC] dark:bg-[#0D121D] flex items-center justify-between gap-2 shrink-0">
                <span className="inline-flex items-center gap-1.5 text-[11.5px] text-[#64748B] dark:text-[#94A3B8]">
                  <Eye className="w-3.5 h-3.5 text-[#2563EB]" />
                  <span>只读会话巡检（不清除坐席未读提醒）</span>
                </span>
                <button
                  type="button"
                  onClick={() => onOpenInInbox(contact.id)}
                  className="text-[11.5px] font-semibold text-[#2563EB] dark:text-[#60A5FA] hover:underline shrink-0"
                >
                  去收件箱回复 →
                </button>
              </div>

              <div
                ref={msgScrollRef}
                className="flex-1 min-h-0 overflow-y-auto overscroll-contain [transform:translateZ(0)] p-3.5 space-y-3 bg-[#F8FAFC]/45 dark:bg-[#0B0F19]/45"
              >
                {messages.length === 0 ? (
                  <div className="py-12 text-center text-[#94A3B8] space-y-1.5">
                    <MessageSquare className="w-6 h-6 mx-auto opacity-60" />
                    <div>暂无历史 WhatsApp 会话消息</div>
                  </div>
                ) : (
                  messages.map((m) => {
                    if (m.msg_type === 'gap_marker') {
                      return (
                        <div key={m.id} className="py-1 flex justify-center">
                          <span className="px-2.5 py-0.5 rounded-full border border-dashed border-[#CBD5E1] dark:border-[#2A3548] bg-white dark:bg-[#121826] text-[11px] text-[#64748B]">
                            {m.content}
                          </span>
                        </div>
                      );
                    }

                    if (m.ack_status === 'blocked') {
                      return (
                        <div
                          key={m.id}
                          className="p-2.5 rounded-xl border border-rose-200 dark:border-rose-900/70 bg-rose-50/85 dark:bg-rose-950/30 space-y-1"
                        >
                          <div className="flex items-center justify-between gap-2 text-[11px] text-rose-700 dark:text-rose-300 font-semibold">
                            <span className="inline-flex items-center gap-1">
                              <Ban className="w-3.5 h-3.5" />
                              <span>Sealo Shield 事前拦截 · {m.sender_name || '坐席'}</span>
                            </span>
                            <span className="font-mono opacity-80">
                              {formatDateTimeShort(m.sent_at)}
                            </span>
                          </div>
                          <div className="text-xs text-[#0F172A] dark:text-[#F1F5F9] break-words">
                            {m.content}
                          </div>
                        </div>
                      );
                    }

                    if (m.is_revoked) {
                      return (
                        <div
                          key={m.id}
                          className="p-2.5 rounded-xl border border-amber-200 dark:border-amber-900/60 bg-amber-50/80 dark:bg-amber-950/25 space-y-1"
                        >
                          <div className="flex items-center justify-between gap-2 text-[11px] text-amber-800 dark:text-amber-300 font-semibold">
                            <span className="inline-flex items-center gap-1">
                              <ShieldAlert className="w-3.5 h-3.5 text-rose-600" />
                              <span>防撤回固证 ({m.channel_name || `通道 #${m.channel_id}`})</span>
                            </span>
                            <span className="font-mono">{formatDateTimeShort(m.sent_at)}</span>
                          </div>
                          <div className="text-xs text-[#334155] dark:text-[#CBD5E1] line-through break-words">
                            {m.content}
                          </div>
                        </div>
                      );
                    }

                    const isOut = m.direction === 'out';
                    const trackTag =
                      m.channel_type === 'waba_api'
                        ? 'W'
                        : m.share_mode === 'bound_private'
                        ? '私'
                        : '主';
                    const senderLabel = isOut
                      ? m.source === 'mobile_app'
                        ? '手机端发送'
                        : m.source === 'ai'
                        ? 'AI 自动回复'
                        : m.sender_name || '团队坐席'
                      : contact.display_name;
                    const mediaUrl = m.media_url ? buildMediaURL(m.media_url) : '';

                    return (
                      <div
                        key={m.id}
                        className={`flex flex-col ${isOut ? 'items-end' : 'items-start'} space-y-1`}
                      >
                        <div className="flex items-center gap-1.5 text-[10.5px] text-[#64748B] dark:text-[#94A3B8]">
                          <span
                            className={`px-1 py-0 rounded border font-bold leading-4 ${
                              trackTag === '私'
                                ? 'bg-[#EFF6FF] text-[#1D4ED8] border-[#BFDBFE] dark:bg-[#1E3A8A]/50 dark:text-[#93C5FD] dark:border-[#1E40AF]'
                                : trackTag === 'W'
                                ? 'bg-emerald-50 text-emerald-700 border-emerald-200 dark:bg-emerald-950/50 dark:text-emerald-300 dark:border-emerald-800'
                                : 'bg-indigo-50 text-indigo-700 border-indigo-200 dark:bg-indigo-950/50 dark:text-indigo-300 dark:border-indigo-800'
                            }`}
                          >
                            {trackTag}
                          </span>
                          <span className="truncate max-w-[140px]">
                            {m.channel_name || `通道 #${m.channel_id}`}
                          </span>
                          <span>·</span>
                          <span className="font-medium text-[#334155] dark:text-[#CBD5E1] truncate max-w-[110px]">
                            {senderLabel}
                          </span>
                          <span className="font-mono">{formatDateTimeShort(m.sent_at)}</span>
                        </div>

                        <div
                          className={`max-w-[88%] rounded-xl border overflow-hidden ${
                            isOut
                              ? 'bg-[#EFF6FF] dark:bg-[#1E3A8A]/35 border-[#BFDBFE] dark:border-[#1E40AF]/80 text-[#0F172A] dark:text-[#F1F5F9]'
                              : 'bg-white dark:bg-[#151E30] border-[#E2E8F0] dark:border-[#26334D] text-[#0F172A] dark:text-[#F1F5F9]'
                          }`}
                        >
                          {m.quote_preview && (
                            <div className="mx-3 mt-2 px-2 py-1 rounded bg-black/[0.04] dark:bg-white/[0.06] border-l-2 border-[#2563EB] text-[11px] text-[#64748B] dark:text-[#94A3B8] truncate">
                              引用：{m.quote_preview}
                            </div>
                          )}

                          <div className="px-3 py-2 space-y-1.5">
                            {m.msg_type === 'image' && mediaUrl ? (
                              <>
                                <img
                                  src={mediaUrl}
                                  alt="会话图片"
                                  loading="lazy"
                                  onClick={() => onPreviewImage(mediaUrl)}
                                  className="max-h-44 w-auto rounded-lg cursor-zoom-in border border-black/[0.06] dark:border-white/[0.08] object-contain"
                                />
                                {m.content &&
                                  m.content !== '[图片]' &&
                                  m.content !== '[图片消息]' && (
                                    <div className="text-xs leading-relaxed whitespace-pre-wrap break-words">
                                      {m.content}
                                    </div>
                                  )}
                              </>
                            ) : m.msg_type === 'video' && mediaUrl && !mediaLoadFailedIds[m.id] ? (
                              (() => {
                                const lines = (m.content || '').split('\n');
                                const firstLine = (lines[0] || '').trim();
                                const isPlaceholder =
                                  firstLine === '' ||
                                  firstLine === '[视频]' ||
                                  firstLine === '[视频消息]';
                                const hasFilename =
                                  lines.length > 1 || /\.[a-z0-9]{1,12}$/i.test(firstLine);
                                const fileTitle = isPlaceholder
                                  ? '视频附件'
                                  : hasFilename
                                  ? firstLine
                                  : '视频附件';
                                const extraCaption = isPlaceholder
                                  ? lines.slice(1).join('\n').trim()
                                  : hasFilename
                                  ? lines.slice(1).join('\n').trim()
                                  : firstLine;
                                return (
                                  <div className="space-y-1.5">
                                    <div className="rounded-lg overflow-hidden border border-black/[0.08] dark:border-white/[0.1] bg-slate-950">
                                      <video
                                        src={mediaUrl}
                                        controls
                                        playsInline
                                        preload="metadata"
                                        onError={() =>
                                          setMediaLoadFailedIds((p) => ({ ...p, [m.id]: true }))
                                        }
                                        className="max-h-52 w-full block"
                                      />
                                      <div className="px-2 py-1 bg-white/95 dark:bg-[#0D121D] border-t border-black/[0.06] dark:border-white/[0.08] flex items-center justify-between gap-2 text-[11px] text-[#475569] dark:text-[#94A3B8]">
                                        <span className="inline-flex items-center gap-1 min-w-0 truncate">
                                          <Film className="w-3 h-3 text-[#2563EB] shrink-0" />
                                          <span className="truncate">{fileTitle}</span>
                                        </span>
                                        <a
                                          href={mediaUrl}
                                          download={fileTitle}
                                          target="_blank"
                                          rel="noreferrer"
                                          className="inline-flex items-center gap-0.5 text-[#2563EB] hover:underline shrink-0"
                                        >
                                          <Download className="w-3 h-3" />
                                          <span>下载</span>
                                        </a>
                                      </div>
                                    </div>
                                    {extraCaption && (
                                      <div className="text-xs leading-relaxed whitespace-pre-wrap break-words">
                                        {extraCaption}
                                      </div>
                                    )}
                                  </div>
                                );
                              })()
                            ) : m.msg_type === 'audio' && mediaUrl && !mediaLoadFailedIds[m.id] ? (
                              (() => {
                                const lines = (m.content || '').split('\n');
                                const firstLine = (lines[0] || '').trim();
                                const isPlaceholder =
                                  firstLine === '' ||
                                  firstLine === '[语音消息]' ||
                                  firstLine === '[音频]';
                                const fileTitle = isPlaceholder ? '语音 / 音频消息' : firstLine;
                                const extraCaption = lines.slice(1).join('\n').trim();
                                return (
                                  <div className="space-y-1.5">
                                    <div className="p-2 rounded-lg bg-white/80 dark:bg-[#0D121D] border border-[#CBD5E1]/80 dark:border-[#2A3548] space-y-1.5">
                                      <div className="flex items-center justify-between gap-2 text-xs">
                                        <span className="inline-flex items-center gap-1.5 min-w-0 font-medium truncate">
                                          <Music className="w-3.5 h-3.5 text-[#2563EB] shrink-0" />
                                          <span className="truncate">{fileTitle}</span>
                                        </span>
                                        <a
                                          href={mediaUrl}
                                          download={fileTitle}
                                          target="_blank"
                                          rel="noreferrer"
                                          className="text-[#64748B] hover:text-[#2563EB] shrink-0"
                                          title="下载音频文件"
                                        >
                                          <Download className="w-3.5 h-3.5" />
                                        </a>
                                      </div>
                                      <audio
                                        src={mediaUrl}
                                        controls
                                        preload="metadata"
                                        onError={() =>
                                          setMediaLoadFailedIds((p) => ({ ...p, [m.id]: true }))
                                        }
                                        className="w-full h-8 block"
                                      />
                                    </div>
                                    {extraCaption && (
                                      <div className="text-xs leading-relaxed whitespace-pre-wrap break-words">
                                        {extraCaption}
                                      </div>
                                    )}
                                  </div>
                                );
                              })()
                            ) : (m.msg_type === 'document' ||
                                ((m.msg_type === 'video' || m.msg_type === 'audio') &&
                                  mediaLoadFailedIds[m.id])) &&
                              mediaUrl ? (
                              <a
                                href={mediaUrl}
                                target="_blank"
                                rel="noreferrer"
                                className="flex items-center gap-2 p-2 rounded-lg bg-white/80 dark:bg-[#0D121D] border border-[#CBD5E1]/80 dark:border-[#2A3548] hover:border-[#2563EB] transition-colors"
                              >
                                <FileText className="w-4 h-4 text-[#2563EB] shrink-0" />
                                <span className="truncate font-medium">
                                  {(m.content || '附件文件').split('\n')[0]}
                                </span>
                                <Download className="w-3.5 h-3.5 text-[#64748B] ml-auto shrink-0" />
                              </a>
                            ) : (
                              <div className="text-xs leading-relaxed whitespace-pre-wrap break-words">
                                {m.content || `[${m.msg_type}]`}
                              </div>
                            )}
                          </div>

                          {m.translated_text && (
                            <div className="px-3 py-1.5 border-t border-black/[0.06] dark:border-white/[0.08] bg-white/60 dark:bg-black/15 text-[11.5px] text-[#1D4ED8] dark:text-[#93C5FD] whitespace-pre-wrap break-words">
                              {m.translated_text}
                            </div>
                          )}
                        </div>
                      </div>
                    );
                  })
                )}
              </div>
            </div>
          )}
        </aside>
      </>
    );
  }
);
