import React, { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import {
  Search,
  Languages,
  Send,
  ShieldAlert,
  Check,
  CheckCheck,
  Ban,
  Copy,
  Sparkles,
  X,
  MessageSquarePlus,
  Clock,
  ArrowRightLeft,
  Sun,
  Moon,
  Coffee,
  Tag,
  Plus,
  Pencil,
  StickyNote,
  Paperclip,
  FileText,
  Film,
  Music,
  Download,
  ZoomIn,
  PanelLeftClose,
  PanelLeftOpen,
  PanelRightClose,
  PanelRightOpen,
  UploadCloud,
  ChevronDown,
  ChevronUp,
  ChevronRight,
  Globe2,
  Settings2,
  SlidersHorizontal,
  Bot,
  Pin,
  History,
  UserCheck,
  MessageSquareText,
  Lock,
  Quote,
  BookmarkPlus,
  Mail,
  Phone,
  UserPlus,
  Loader2,
  AlertCircle,
  RotateCcw,
  Inbox,
  Users,
  Flame,
  BadgeCheck,
  Sprout,
  ArchiveX,
  Bookmark,
  Smile,
  SmilePlus,
} from 'lucide-react';
import {
  apiFetch,
  apiUpload,
  buildMediaURL,
  ChannelWindowMeta,
  ContactFollowUp,
  ContactIdentity,
  ContactItem,
  GroupCollaboratorBrief,
  InboxSeatNode,
  InboxTreeResponse,
  MessageReactionItem,
  QualStatus,
  TimelineMessage,
  User,
  WAChannel,
} from '../lib/api';
import { formatCountryNameZh } from '../lib/country';
import {
  getJumboEmojiCount,
  hasTranslatableLetters,
  QUICK_REACTION_EMOJIS,
} from '../lib/emojiData';
import { EmojiPickerPopover } from './EmojiPickerPopover';
import {
  DICT_COLOR_OPTIONS,
  DictColor,
  getColorMeta,
  LangDictItem,
  OUTBOUND_LANG_RAW,
  resolveOutboundLangLabel,
  resolveStageMeta,
  resolveTagPillClass,
  STAGE_CATEGORY_META,
  StageDictItem,
  TagDictItem,
} from '../lib/dictionary';
import { subscribeWSEvents, useAppStore } from '../stores/appStore';
import { Avatar, Badge, Modal, SegmentedTabs, SelectField } from './ui/Primitives';
import { toast } from './ui/Toast';

function computeSolarCompass(tz: string): {
  timeStr: string;
  statusLabel: string;
  isAwake: boolean;
} {
  if (!tz || !tz.trim()) {
    return {
      timeStr: '--:--',
      statusLabel: '纯隐私标识进线 · 获得号码后自动计算当地作息',
      isAwake: true,
    };
  }
  const safeTZ = tz.trim();
  try {
    const now = new Date();
    const timeStr = new Intl.DateTimeFormat('en-US', {
      timeZone: safeTZ,
      hour: '2-digit',
      minute: '2-digit',
      hour12: true,
    }).format(now);

    const parts = new Intl.DateTimeFormat('en-US', {
      timeZone: safeTZ,
      hour: 'numeric',
      minute: 'numeric',
      hour12: false,
    }).formatToParts(now);

    const h = Number(parts.find((p) => p.type === 'hour')?.value || 12) % 24;
    const isAwake = h >= 8 && h < 21;

    return {
      timeStr,
      statusLabel: isAwake ? '黄金工作时段 · 适合即时沟通' : '当地休息时段 · 建议静音留言',
      isAwake,
    };
  } catch {
    return { timeStr: '--:--', statusLabel: '时区待识别', isAwake: true };
  }
}

function formatCompactZoneBadge(tz?: string): {
  time24: string;
  phase: 'morning' | 'day' | 'evening' | 'night';
  phaseLabel: string;
  fullTZ: string;
} | null {
  if (!tz || !tz.trim()) return null;
  const safeTZ = tz.trim();
  try {
    const now = new Date();
    const parts = new Intl.DateTimeFormat('en-US', {
      timeZone: safeTZ,
      hour: '2-digit',
      minute: '2-digit',
      hour12: false,
    }).formatToParts(now);

    const rawHour = Number(parts.find((p) => p.type === 'hour')?.value || 0) % 24;
    const hh = String(rawHour).padStart(2, '0');
    const mm = parts.find((p) => p.type === 'minute')?.value || '00';

    let phase: 'morning' | 'day' | 'evening' | 'night' = 'night';
    let phaseLabel = '深夜休息时段';
    if (rawHour >= 7 && rawHour < 9) {
      phase = 'morning';
      phaseLabel = '清晨时段';
    } else if (rawHour >= 9 && rawHour < 18) {
      phase = 'day';
      phaseLabel = '黄金工作时段';
    } else if (rawHour >= 18 && rawHour < 22) {
      phase = 'evening';
      phaseLabel = '晚间时段';
    }

    return {
      time24: `${hh}:${mm}`,
      phase,
      phaseLabel,
      fullTZ: safeTZ,
    };
  } catch {
    return null;
  }
}

function inferDisplayLanguage(countryCode?: string, primaryPhone?: string): string {
  const cc = (countryCode || '').trim().toUpperCase();
  const phone = (primaryPhone || '').trim();
  if (
    cc === 'CN' ||
    cc === 'HK' ||
    cc === 'MO' ||
    cc === 'TW' ||
    phone.startsWith('+86') ||
    phone.startsWith('+852') ||
    phone.startsWith('+853') ||
    phone.startsWith('+886')
  ) {
    return '中文 Chinese（默认原文直发）';
  }
  switch (cc) {
    case 'BR':
    case 'PT':
    case 'AO':
    case 'MZ':
      return '葡萄牙语 Portuguese';
    case 'ES':
    case 'MX':
    case 'AR':
    case 'CO':
    case 'CL':
    case 'PE':
      return '西班牙语 Spanish';
    case 'SA':
    case 'AE':
    case 'EG':
    case 'IQ':
    case 'QA':
    case 'KW':
      return '阿拉伯语 Arabic';
    case 'FR':
      return '法语 French';
    case 'DE':
    case 'AT':
    case 'CH':
      return '德语 German';
    case 'IT':
      return '意大利语 Italian';
    case 'RU':
    case 'BY':
    case 'KZ':
      return '俄语 Russian';
    case 'JP':
      return '日语 Japanese';
    case 'KR':
      return '韩语 Korean';
    case 'TH':
      return '泰语 Thai';
    case 'TR':
      return '土耳其语 Turkish';
    case 'ID':
      return '印尼语 / 英语';
    case 'VN':
      return '越南语 / 英语';
    default:
      return '英语 English';
  }
}

function getCalendarDayKey(iso: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(
    d.getDate()
  ).padStart(2, '0')}`;
}

function formatDateDividerLabel(iso: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  const now = new Date();
  const todayStart = new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime();
  const msgStart = new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime();
  const diffDays = Math.round((todayStart - msgStart) / 86400000);
  if (diffDays === 0) return '今天';
  if (diffDays === 1) return '昨天';
  if (d.getFullYear() === now.getFullYear()) {
    return `${d.getMonth() + 1}月${d.getDate()}日`;
  }
  return `${d.getFullYear()}年${d.getMonth() + 1}月${d.getDate()}日`;
}

function formatFollowUpTime(iso: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  const month = String(d.getMonth() + 1).padStart(2, '0');
  const day = String(d.getDate()).padStart(2, '0');
  const hh = String(d.getHours()).padStart(2, '0');
  const mm = String(d.getMinutes()).padStart(2, '0');
  return `${month}-${day} ${hh}:${mm}`;
}

function formatFileSize(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(2)} MB`;
}

function formatRemainingWindow(seconds: number): string {
  if (seconds <= 0) return '0m';
  const hrs = Math.floor(seconds / 3600);
  const mins = Math.floor((seconds % 3600) / 60);
  if (hrs > 0) return `${hrs}小时 ${mins}分`;
  return `${Math.max(1, mins)}分钟`;
}

function formatTimeoutDuration(mins: number): string {
  if (mins >= 60) {
    return `${Math.floor(mins / 60)}h`;
  }
  return `${mins}m`;
}

const SEAT_AVATAR_PALETTES = [
  'bg-gradient-to-br from-blue-500 to-indigo-600 text-white',
  'bg-gradient-to-br from-violet-500 to-purple-600 text-white',
  'bg-gradient-to-br from-cyan-500 to-blue-600 text-white',
  'bg-gradient-to-br from-emerald-500 to-teal-600 text-white',
  'bg-gradient-to-br from-amber-500 to-orange-600 text-white',
  'bg-gradient-to-br from-rose-500 to-pink-600 text-white',
];

function hashSeatName(str: string): number {
  let h = 0;
  for (let i = 0; i < str.length; i++) {
    h = (h << 5) - h + str.charCodeAt(i);
    h |= 0;
  }
  return Math.abs(h);
}

function getSeatAvatarMeta(name: string): { initials: string; palette: string } {
  const clean = (name || 'S').trim();
  const initials = /^[\u4e00-\u9fa5]/.test(clean)
    ? clean.slice(0, 1)
    : clean.slice(0, 2).toUpperCase();
  const palette = SEAT_AVATAR_PALETTES[hashSeatName(clean) % SEAT_AVATAR_PALETTES.length];
  return { initials, palette };
}

const SeatMicroAvatar: React.FC<{
  name: string;
  src?: string;
  dotColor: string;
  active: boolean;
}> = ({ name, src, dotColor, active }) => {
  const [imgFailed, setImgFailed] = useState(false);
  const resolvedSrc = buildMediaURL(src);

  useEffect(() => {
    setImgFailed(false);
  }, [resolvedSrc]);

  const avatarMeta = getSeatAvatarMeta(name);
  const showPhoto = Boolean(resolvedSrc && resolvedSrc.trim() && !imgFailed);

  return (
    <span className="relative inline-flex shrink-0">
      {showPhoto ? (
        <img
          src={resolvedSrc}
          alt={name}
          onError={() => setImgFailed(true)}
          className="w-5 h-5 rounded-md object-cover bg-[#E2E8F0] dark:bg-[#1E293B] shadow-sm ring-1 ring-black/[0.08] dark:ring-white/15 select-none"
        />
      ) : (
        <span
          className={`w-5 h-5 rounded-md text-[10px] font-semibold flex items-center justify-center shadow-sm ring-1 ring-inset ring-white/25 select-none leading-none ${avatarMeta.palette}`}
        >
          {avatarMeta.initials}
        </span>
      )}
      <span
        className={`absolute -bottom-0.5 -right-0.5 w-2 h-2 rounded-full ring-[1.5px] ${
          active ? 'ring-white dark:ring-[#192234]' : 'ring-[#F6F8FB] dark:ring-[#0D1320]'
        } ${dotColor}`}
      />
    </span>
  );
};

function renderSidebarCount(
  count: number,
  opts?: { active?: boolean; tone?: 'default' | 'amber' | 'orange' | 'rose' | 'emerald' }
) {
  if (count <= 0) {
    return (
      <span className="font-mono text-[11px] text-[#CBD5E1] dark:text-[#475569] px-1 select-none transition-colors group-hover:text-[#94A3B8] shrink-0">
        0
      </span>
    );
  }
  const active = Boolean(opts?.active);
  const tone = opts?.tone || 'default';
  const cls = active
    ? 'bg-[#EFF6FF] text-[#2563EB] dark:bg-[#2563EB]/25 dark:text-[#93C5FD] font-semibold'
    : tone === 'rose'
    ? 'bg-rose-100/90 text-rose-700 dark:bg-rose-950/70 dark:text-rose-300 ring-1 ring-inset ring-rose-500/20 font-semibold'
    : tone === 'emerald'
    ? 'bg-emerald-100/90 text-emerald-700 dark:bg-emerald-950/70 dark:text-emerald-300 ring-1 ring-inset ring-emerald-500/20 font-semibold'
    : tone === 'amber'
    ? 'bg-amber-100/90 text-amber-700 dark:bg-amber-950/70 dark:text-amber-300 ring-1 ring-inset ring-amber-500/20 font-semibold'
    : tone === 'orange'
    ? 'bg-orange-100/90 text-orange-700 dark:bg-orange-950/70 dark:text-orange-300 ring-1 ring-inset ring-orange-500/20 font-semibold'
    : 'bg-[#E2E8F0]/85 text-[#334155] dark:bg-[#1E293B] dark:text-[#CBD5E1] font-medium';
  return (
    <span
      className={`px-1.5 py-0.5 min-w-[20px] text-center rounded-full font-mono text-[11px] leading-none shrink-0 ${cls}`}
    >
      {count}
    </span>
  );
}

type PoolTargetKey =
  | 'pool_unassigned'
  | 'pool_key'
  | 'pool_valid'
  | 'pool_nurture'
  | 'pool_invalid';

function normalizeQual(raw?: string): QualStatus {
  const v = (raw || '').trim().toLowerCase();
  if (v === 'key') return 'key';
  if (v === 'valid') return 'valid';
  if (v === 'nurture' || v === 'pending') return 'nurture';
  if (v === 'invalid') return 'invalid';
  return 'unprocessed';
}

const QUAL_OPTIONS: {
  value: QualStatus;
  label: string;
  tip: string;
  activeClass: string;
}[] = [
  {
    value: 'unprocessed',
    label: '未定级',
    tip: '新进线默认状态，留在「我的会话」常规跟进',
    activeClass: 'bg-white dark:bg-[#1E293B] text-[#0F172A] dark:text-white shadow-sm',
  },
  {
    value: 'key',
    label: '重点',
    tip: '高意向大客户，归入左侧「重点客户池」重点盯盘',
    activeClass: 'bg-rose-500 text-white shadow-sm shadow-rose-500/25',
  },
  {
    value: 'valid',
    label: '有效',
    tip: '确认属于真实采购意向，归入左侧「有效跟进池」',
    activeClass: 'bg-emerald-600 text-white shadow-sm shadow-emerald-500/25',
  },
  {
    value: 'nurture',
    label: '待培育',
    tip: '暂缓成交或意向待观察，归入「待培育池」并从「我的会话」降噪（客户再来信自动激活）',
    activeClass: 'bg-amber-500 text-white shadow-sm shadow-amber-500/25',
  },
  {
    value: 'invalid',
    label: '无效',
    tip: '移入左侧「无效线索池」并自动释放坐席归属',
    activeClass: 'bg-slate-600 text-white shadow-sm',
  },
];

const POOL_MOVE_OPTIONS: {
  key: PoolTargetKey;
  label: string;
  desc: string;
  Icon: React.ComponentType<{ className?: string }>;
  iconBoxClass: string;
  hoverCardClass: string;
  activeCardClass: string;
  activeBadgeClass: string;
  defaultRelease: boolean;
}[] = [
  {
    key: 'pool_key',
    label: '重点客户池',
    desc: '高意向重点盯盘客户（保留在我的会话）',
    Icon: Flame,
    iconBoxClass:
      'bg-rose-100 text-rose-600 ring-1 ring-rose-200/80 dark:bg-rose-950/70 dark:text-rose-400 dark:ring-rose-800/60',
    hoverCardClass:
      'hover:border-rose-300 hover:bg-rose-50/65 dark:hover:border-rose-700/80 dark:hover:bg-rose-950/35',
    activeCardClass:
      'border-rose-400 bg-rose-50/90 ring-1 ring-rose-300/70 dark:border-rose-600 dark:bg-rose-950/45 dark:ring-rose-700/50',
    activeBadgeClass: 'bg-rose-600 text-white',
    defaultRelease: false,
  },
  {
    key: 'pool_valid',
    label: '有效跟进池',
    desc: '常规真实询盘持续跟进（保留在我的会话）',
    Icon: BadgeCheck,
    iconBoxClass:
      'bg-emerald-100 text-emerald-600 ring-1 ring-emerald-200/80 dark:bg-emerald-950/70 dark:text-emerald-400 dark:ring-emerald-800/60',
    hoverCardClass:
      'hover:border-emerald-300 hover:bg-emerald-50/65 dark:hover:border-emerald-700/80 dark:hover:bg-emerald-950/35',
    activeCardClass:
      'border-emerald-400 bg-emerald-50/90 ring-1 ring-emerald-300/70 dark:border-emerald-600 dark:bg-emerald-950/45 dark:ring-emerald-700/50',
    activeBadgeClass: 'bg-emerald-600 text-white',
    defaultRelease: false,
  },
  {
    key: 'pool_nurture',
    label: '待培育池',
    desc: '暂缓或意向未明，从主列表降噪，来信自动激活',
    Icon: Sprout,
    iconBoxClass:
      'bg-amber-100 text-amber-600 ring-1 ring-amber-200/80 dark:bg-amber-950/70 dark:text-amber-400 dark:ring-amber-800/60',
    hoverCardClass:
      'hover:border-amber-300 hover:bg-amber-50/65 dark:hover:border-amber-700/80 dark:hover:bg-amber-950/35',
    activeCardClass:
      'border-amber-400 bg-amber-50/90 ring-1 ring-amber-300/70 dark:border-amber-600 dark:bg-amber-950/45 dark:ring-amber-700/50',
    activeBadgeClass: 'bg-amber-500 text-white',
    defaultRelease: false,
  },
  {
    key: 'pool_invalid',
    label: '无效线索池',
    desc: '广告推销 / 空错号 / 非目标客群',
    Icon: ArchiveX,
    iconBoxClass:
      'bg-slate-200/85 text-slate-600 ring-1 ring-slate-300/80 dark:bg-slate-800 dark:text-slate-300 dark:ring-slate-700',
    hoverCardClass:
      'hover:border-slate-400 hover:bg-slate-100/85 dark:hover:border-slate-500 dark:hover:bg-slate-800/70',
    activeCardClass:
      'border-slate-400 bg-slate-100 ring-1 ring-slate-300 dark:border-slate-500 dark:bg-slate-800/85 dark:ring-slate-600',
    activeBadgeClass: 'bg-slate-600 text-white',
    defaultRelease: true,
  },
  {
    key: 'pool_unassigned',
    label: '待分配公海',
    desc: '释放坐席归属，供团队重新认领',
    Icon: Globe2,
    iconBoxClass:
      'bg-sky-100 text-sky-600 ring-1 ring-sky-200/80 dark:bg-sky-950/70 dark:text-sky-400 dark:ring-sky-800/60',
    hoverCardClass:
      'hover:border-sky-300 hover:bg-sky-50/65 dark:hover:border-sky-700/80 dark:hover:bg-sky-950/35',
    activeCardClass:
      'border-sky-400 bg-sky-50/90 ring-1 ring-sky-300/70 dark:border-sky-600 dark:bg-sky-950/45 dark:ring-sky-700/50',
    activeBadgeClass: 'bg-sky-600 text-white',
    defaultRelease: true,
  },
];

function classifyContactPools(c: ContactItem) {
  const qual = normalizeQual(c.qual_status);
  if (c.is_group) {
    const isUnassignedPool = !c.owner_user_id;
    return {
      qual,
      isKey: false,
      isValid: false,
      isNurture: false,
      isInvalid: false,
      isNoiseReduced: false,
      isUnassignedPool,
      currentPool: (isUnassignedPool ? 'pool_unassigned' : null) as PoolTargetKey | null,
    };
  }
  const isKey = qual === 'key';
  const isValid = qual === 'valid';
  const isNurture = qual === 'nurture';
  const isInvalid = qual === 'invalid';
  const isNoiseReduced = isNurture || isInvalid;
  const isUnassignedPool = !c.owner_user_id && !isNoiseReduced;
  let currentPool: PoolTargetKey | null = null;
  if (isInvalid) currentPool = 'pool_invalid';
  else if (isNurture) currentPool = 'pool_nurture';
  else if (isKey) currentPool = 'pool_key';
  else if (isValid) currentPool = 'pool_valid';
  else if (isUnassignedPool) currentPool = 'pool_unassigned';
  return {
    qual,
    isKey,
    isValid,
    isNurture,
    isInvalid,
    isNoiseReduced,
    isUnassignedPool,
    currentPool,
  };
}

function getQualLabel(raw?: string) {
  return QUAL_OPTIONS.find((q) => q.value === normalizeQual(raw))?.label || '未定级';
}

function isUserContactParticipant(c: ContactItem, uid?: number | null): boolean {
  if (!uid) return false;
  if (c.owner_user_id === uid) return true;
  return Boolean(c.is_group && c.participant_user_ids?.includes(uid));
}

const QUICK_SNIPPETS = [
  {
    label: '首响问候',
    text: '您好！很高兴收到您的询盘，我是负责贵司区域的产品经理，请问您本次计划采购的数量与目标交期是？',
  },
  {
    label: 'FOB 报价说明',
    text: '以上报价为深圳港 FOB 含包装单价，支持 30% T/T 定金排产，尾款见提单副本支付。',
  },
  {
    label: '交期确认',
    text: '常规规格现货可在收到定金后 5 个工作日内发出，定制包装大货交期约 15 天。',
  },
  {
    label: '官方对公提醒',
    text: '请务必核对本公司唯一官方收款账户，切勿向任何未经认证的个人账户汇款。',
  },
];

type OwnerFilter =
  | 'all'
  | 'mine'
  | 'ai_takeover'
  | 'pool_unassigned'
  | 'pool_key'
  | 'pool_valid'
  | 'pool_nurture'
  | 'pool_invalid'
  | number;

type QuickScopeFilter = 'all' | 'unread' | 'unreplied' | 'valid';

interface SavedCustomView {
  id: string;
  name: string;
  icon: string;
  quickScope: QuickScopeFilter;
  stageFilterKey: string | null;
  tagFilterLabel?: string | null;
  filterUnlinkedOnly: boolean;
  filterSharedMainOnly: boolean;
  filterTimeoutOnly: boolean;
}

const DEFAULT_CUSTOM_VIEWS: SavedCustomView[] = [
  {
    id: 'preset_timeout',
    name: '超时未回重点单',
    icon: '🔥',
    quickScope: 'unreplied',
    stageFilterKey: null,
    filterUnlinkedOnly: false,
    filterSharedMainOnly: false,
    filterTimeoutOnly: true,
  },
  {
    id: 'preset_unlinked',
    name: '待引流私号线索',
    icon: '📱',
    quickScope: 'all',
    stageFilterKey: null,
    filterUnlinkedOnly: true,
    filterSharedMainOnly: false,
    filterTimeoutOnly: false,
  },
];

type AttachmentMediaKind = 'image' | 'video' | 'audio' | 'document';

function classifyClientFile(file: File): AttachmentMediaKind {
  const dotIdx = file.name.lastIndexOf('.');
  const ext = dotIdx >= 0 ? file.name.slice(dotIdx).toLowerCase() : '';
  switch (ext) {
    case '.png':
    case '.jpg':
    case '.jpeg':
    case '.webp':
    case '.gif':
      return 'image';
    case '.mp4':
    case '.m4v':
    case '.mov':
    case '.webm':
    case '.3gp':
      return 'video';
    case '.mp3':
    case '.m4a':
    case '.aac':
    case '.ogg':
    case '.oga':
    case '.opus':
    case '.wav':
    case '.amr':
    case '.flac':
      return 'audio';
    default:
      if (!ext) {
        if (file.type.startsWith('image/') && file.type !== 'image/svg+xml') return 'image';
        if (
          file.type === 'video/mp4' ||
          file.type === 'video/quicktime' ||
          file.type === 'video/webm' ||
          file.type === 'video/3gpp'
        ) {
          return 'video';
        }
        if (file.type.startsWith('audio/')) return 'audio';
      }
      return 'document';
  }
}

function hasDraggedFiles(dt?: DataTransfer | null): boolean {
  return Boolean(dt && Array.from(dt.types || []).includes('Files'));
}

interface OptimisticOutboundItem {
  tempId: number;
  clientKey: string;
  contactId: number;
  channelId: number;
  channelName: string;
  channelType: string;
  shareMode: 'shared_main' | 'bound_private';
  senderUserId?: number;
  senderName: string;
  contentToSend: string;
  rawDraft: string;
  origNote: string;
  autoTrans: boolean;
  targetLang: string;
  quotedSnapshot: { id: number; sender: string; text: string } | null;
  quotePreview: string;
  file: File | null;
  localBlobUrl: string;
  msgType: 'text' | AttachmentMediaKind;
  sentAt: string;
  enqueuedEpoch: number;
  status: 'sending' | 'failed' | 'blocked';
  errorReason?: string;
}

interface OptimisticWhisperItem {
  tempId: number;
  clientKey: string;
  contactId: number;
  authorUserId?: number;
  authorName: string;
  entryType: 'manual' | 'whisper';
  content: string;
  createdAt: string;
  status: 'sending' | 'failed';
  errorReason?: string;
}

interface OutboundSendSnapshot {
  contactId: number;
  channelId: number;
  channelName: string;
  channelType: string;
  shareMode: 'shared_main' | 'bound_private';
  targetLang: string;
  contentToSend: string;
  rawDraft: string;
  origNote: string;
  autoTrans: boolean;
  file: File | null;
  quotedSnapshot: { id: number; sender: string; text: string } | null;
}

interface HistorySyncMeta {
  supported: boolean;
  has_anchor: boolean;
  online_channel_id?: number;
  online_channel_name?: string;
  reason?: string;
}

type TimelineEntry =
  | {
      kind: 'message';
      tsMs: number;
      iso: string;
      msg: TimelineMessage;
      clientKey?: string;
      optimistic?: OptimisticOutboundItem;
    }
  | {
      kind: 'followup';
      tsMs: number;
      iso: string;
      fu: ContactFollowUp;
      clientKey?: string;
      optimisticWhisper?: OptimisticWhisperItem;
    };

type AccordionKey = 'contact' | 'basic' | 'notes' | 'tags';
type RightDrawerTab = 'profile' | 'followups';
type FollowUpFilterType = 'all' | 'manual' | 'whisper' | 'system';

interface RecentConfirmedEntry<T> {
  item: T;
  confirmedEpoch: number;
  confirmedAtMs: number;
}

interface ContactSummarySnapshot {
  last_msg_preview: string;
  last_msg_direction?: 'in' | 'out' | string;
  last_msg_at?: string;
  last_msg_sent_at?: string;
  unreplied_minutes?: number;
  last_channel_mode?: 'shared_main' | 'bound_private' | string;
  last_channel_type?: ContactItem['last_channel_type'];
}

interface AuthoritativeContactSummary extends ContactSummarySnapshot {
  tsMs: number;
  msgId: number;
  eventEpoch: number;
  isGroup?: boolean;
  qualStatus?: ContactItem['qual_status'];
  aiTakeover?: boolean;
  hasSharedMain?: boolean;
  hasPrivateChannel?: boolean;
  hasWabaApi?: boolean;
}

const MAX_RECENT_CONFIRMED_PER_CONTACT = 20;
const MAX_RECENT_CONFIRMED_CONTACTS = 50;
const RECENT_CONFIRMED_TTL_MS = 60_000;
const MAX_FOLLOWUPS_LIMIT = 50;
const MAX_CLIENT_KEY_CACHE = 500;
const MAX_SEEN_REALTIME_MSG_IDS = 2000;
const CONTACTS_UNREAD_RECONCILE_DELAY_MS = 350;
const CONTACTS_UNREAD_RECONCILE_MAX_WAIT_MS = 1200;
const LEGACY_ACK_SYNC_DELAY_MS = 120;
const TIMELINE_RECONCILE_QUIET_MS = 180;
const TIMELINE_RECONCILE_MAX_WAIT_MS = 1000;

interface SeenRealtimeMsgEntry {
  contactId: number;
  direction: 'in' | 'out';
  inboundState: 'none' | 'unread' | 'read';
  inboundEpoch: number;
  outboundSeenEpoch: number;
  correctionApplied: boolean;
}

function setBoundedSeenRealtimeMsg(
  map: Map<number, SeenRealtimeMsgEntry>,
  msgId: number,
  entry: SeenRealtimeMsgEntry
) {
  map.delete(msgId);
  map.set(msgId, entry);
  while (map.size > MAX_SEEN_REALTIME_MSG_IDS) {
    const oldestKey = map.keys().next().value;
    if (oldestKey === undefined) break;
    map.delete(oldestKey);
  }
}

function parseTimeMs(raw?: string): number {
  if (!raw) return 0;
  const ms = Date.parse(raw);
  return Number.isNaN(ms) ? 0 : ms;
}

function isServerMsgOlder(
  candTsMs: number,
  candMsgId: number,
  knownTsMs: number,
  knownMsgId: number
): boolean {
  if (knownTsMs > 0 && candTsMs > 0) {
    if (candTsMs < knownTsMs) return true;
    if (candTsMs > knownTsMs) return false;
    return knownMsgId > 0 && candMsgId > 0 && candMsgId < knownMsgId;
  }
  if (knownTsMs > 0 && candTsMs <= 0) {
    if (knownMsgId > 0 && candMsgId > 0) return candMsgId < knownMsgId;
    return true;
  }
  if (knownMsgId > 0 && candMsgId > 0) {
    return candMsgId < knownMsgId;
  }
  return false;
}

function recordRecentConfirmed<T extends { id: number }>(
  map: Map<number, RecentConfirmedEntry<T>[]>,
  contactId: number,
  item: T,
  confirmedEpoch: number,
  prepend: boolean,
  onEvict?: (evictedContactId: number, evictedEntries: RecentConfirmedEntry<T>[]) => void
) {
  const nowMs = Date.now();
  const rawPrev = map.get(contactId) || [];
  const prev: RecentConfirmedEntry<T>[] = [];
  const evicted: RecentConfirmedEntry<T>[] = [];
  for (const entry of rawPrev) {
    if (entry.item.id === item.id) continue;
    if (nowMs - entry.confirmedAtMs <= RECENT_CONFIRMED_TTL_MS) {
      prev.push(entry);
    } else {
      evicted.push(entry);
    }
  }
  const nextEntry: RecentConfirmedEntry<T> = { item, confirmedEpoch, confirmedAtMs: nowMs };
  const combined = prepend ? [nextEntry, ...prev] : [...prev, nextEntry];
  let nextList = combined;
  if (combined.length > MAX_RECENT_CONFIRMED_PER_CONTACT) {
    if (prepend) {
      evicted.push(...combined.slice(MAX_RECENT_CONFIRMED_PER_CONTACT));
      nextList = combined.slice(0, MAX_RECENT_CONFIRMED_PER_CONTACT);
    } else {
      const cut = combined.length - MAX_RECENT_CONFIRMED_PER_CONTACT;
      evicted.push(...combined.slice(0, cut));
      nextList = combined.slice(cut);
    }
  }
  if (onEvict && evicted.length > 0) {
    onEvict(contactId, evicted);
  }
  // Refresh insertion order for bounded LRU across contacts
  map.delete(contactId);
  map.set(contactId, nextList);
  while (map.size > MAX_RECENT_CONFIRMED_CONTACTS) {
    const oldestKey = map.keys().next().value;
    if (oldestKey === undefined) break;
    const oldestEntries = map.get(oldestKey);
    map.delete(oldestKey);
    if (onEvict && oldestEntries && oldestEntries.length > 0) {
      onEvict(oldestKey, oldestEntries);
    }
  }
}

function setBoundedClientKey(map: Map<number, string>, id: number, key: string) {
  map.delete(id);
  map.set(id, key);
  while (map.size > MAX_CLIENT_KEY_CACHE) {
    const oldestKey = map.keys().next().value;
    if (oldestKey === undefined) break;
    map.delete(oldestKey);
  }
}

function computeNextWabaWindow(
  w: ChannelWindowMeta,
  msgSentAt: string,
  nowMs: number
): ChannelWindowMeta {
  const prevMs = parseTimeMs(w.last_inbound_at);
  const msgMs = parseTimeMs(msgSentAt);
  if (prevMs > 0 && (msgMs <= 0 || msgMs <= prevMs)) {
    return {
      ...w,
      can_reach: true,
      unreachable_reason: '',
      has_history: true,
      has_inbound: true,
    };
  }
  if (msgMs > 0) {
    const nextRem = Math.max(0, Math.min(86400, Math.floor((msgMs + 24 * 3600 * 1000 - nowMs) / 1000)));
    if (prevMs === 0 && (w.window_remaining_sec || 0) > 0 && nextRem <= w.window_remaining_sec) {
      return {
        ...w,
        can_reach: true,
        unreachable_reason: '',
        has_history: true,
        has_inbound: true,
      };
    }
    return {
      ...w,
      can_reach: true,
      unreachable_reason: '',
      has_history: true,
      has_inbound: true,
      window_open: nextRem > 0,
      last_inbound_at: msgSentAt,
      window_remaining_sec: nextRem,
    };
  }
  return {
    ...w,
    can_reach: true,
    unreachable_reason: '',
    has_history: true,
    has_inbound: true,
  };
}

export const InboxThreeColumn: React.FC = () => {
  const {
    user,
    inboxSyncTick,
    setActiveTab,
    ownerTreeCollapsed,
    toggleOwnerTree,
    profileDrawerOpen,
    toggleProfileDrawer,
    stageDict,
    tagDict,
    setTagDict,
    langDict,
    setLangDict,
    openDictModal,
    enableSandboxSim,
    inboxFocusContactId,
    clearInboxFocusContact,
    setActiveInboxContactId,
    setActiveInboxContext,
    composerFillRequest,
    clearComposerFillRequest,
    triggerCopilotPrompt,
    copilotOpen,
    toggleCopilot,
    whisperReadMap,
    markWhisperRead,
  } = useAppStore();

  const [treeData, setTreeData] = useState<InboxTreeResponse | null>(null);
  const [ownerFilter, setOwnerFilter] = useState<OwnerFilter>('all');
  const [collapsedGroups, setCollapsedGroups] = useState<Record<string, boolean>>({});

  // Custom views persisted per user in localStorage
  const customViewsStorageKey = `sealo_custom_views_v1_${user?.id || 'default'}`;
  const [customViews, setCustomViews] = useState<SavedCustomView[]>(DEFAULT_CUSTOM_VIEWS);
  const [activeCustomViewId, setActiveCustomViewId] = useState<string | null>(null);
  const [saveViewFormOpen, setSaveViewFormOpen] = useState(false);
  const [saveViewName, setSaveViewName] = useState('');

  useEffect(() => {
    try {
      const raw = localStorage.getItem(customViewsStorageKey);
      if (raw) {
        const parsed = JSON.parse(raw);
        if (Array.isArray(parsed)) {
          setCustomViews(parsed);
          return;
        }
      }
    } catch {
      // ignore storage errors
    }
    setCustomViews(DEFAULT_CUSTOM_VIEWS);
  }, [customViewsStorageKey]);

  const persistCustomViews = (next: SavedCustomView[]) => {
    setCustomViews(next);
    try {
      localStorage.setItem(customViewsStorageKey, JSON.stringify(next));
    } catch {
      // ignore
    }
  };

  const [contacts, setContacts] = useState<ContactItem[]>([]);
  const [chatTypeFilter, setChatTypeFilter] = useState<'all' | 'direct' | 'group'>('all');
  const [quickScope, setQuickScope] = useState<QuickScopeFilter>('all');
  const [stageFilterKey, setStageFilterKey] = useState<string | null>(null);
  const [tagFilterLabel, setTagFilterLabel] = useState<string | null>(null);
  const [filterUnlinkedOnly, setFilterUnlinkedOnly] = useState(false);
  const [filterSharedMainOnly, setFilterSharedMainOnly] = useState(false);
  const [filterTimeoutOnly, setFilterTimeoutOnly] = useState(false);

  const [filterPopoverOpen, setFilterPopoverOpen] = useState(false);
  const [headerStageMenuOpen, setHeaderStageMenuOpen] = useState(false);
  const [headerTagMenuOpen, setHeaderTagMenuOpen] = useState(false);
  const [quickSnippetOpen, setQuickSnippetOpen] = useState(false);
  const [composerEmojiOpen, setComposerEmojiOpen] = useState(false);
  const [reactionPickerMsgId, setReactionPickerMsgId] = useState<number | null>(null);
  const [langMenuOpen, setLangMenuOpen] = useState(false);
  const [langSearchQuery, setLangSearchQuery] = useState('');
  const [savingDictLang, setSavingDictLang] = useState(false);
  const [jidExpandOpen, setJidExpandOpen] = useState(false);

  const [tagSearchQuery, setTagSearchQuery] = useState('');
  const [newDictTagColor, setNewDictTagColor] = useState<DictColor>('blue');
  const [creatingDictTag, setCreatingDictTag] = useState(false);

  const filterPopoverRef = useRef<HTMLDivElement | null>(null);
  const headerStageMenuRef = useRef<HTMLDivElement | null>(null);
  const headerTagMenuRef = useRef<HTMLDivElement | null>(null);
  const quickSnippetRef = useRef<HTMLDivElement | null>(null);
  const composerEmojiRef = useRef<HTMLDivElement | null>(null);
  const langMenuRef = useRef<HTMLDivElement | null>(null);
  const langSearchInputRef = useRef<HTMLInputElement | null>(null);
  const composerTextareaRef = useRef<HTMLTextAreaElement | null>(null);

  const [selectedId, setSelectedId] = useState<number | null>(
    () => useAppStore.getState().inboxFocusContactId
  );
  const [unreadScopeRetainedId, setUnreadScopeRetainedId] = useState<number | null>(null);
  const [activeContact, setActiveContact] = useState<ContactItem | null>(null);
  const [hasSharedMain, setHasSharedMain] = useState(false);
  const [hasPrivateChannel, setHasPrivateChannel] = useState(false);
  const [hasWabaApi, setHasWabaApi] = useState(false);
  const [identities, setIdentities] = useState<ContactIdentity[]>([]);
  const [messages, setMessages] = useState<TimelineMessage[]>([]);
  const messagesRef = useRef<TimelineMessage[]>([]);
  messagesRef.current = messages;
  const [sendableChannels, setSendableChannels] = useState<WAChannel[]>([]);
  const [channelWindows, setChannelWindows] = useState<ChannelWindowMeta[]>([]);
  const [historySyncMeta, setHistorySyncMeta] = useState<HistorySyncMeta | null>(null);
  const [syncingOlderHistory, setSyncingOlderHistory] = useState(false);
  const [historyExhaustedMap, setHistoryExhaustedMap] = useState<Record<number, boolean>>({});
  const [followUps, setFollowUps] = useState<ContactFollowUp[]>([]);
  const [selectedChannelId, setSelectedChannelId] = useState<number>(0);
  const [targetLang, setTargetLang] = useState('English');

  const [translateMode, setTranslateMode] = useState<'preview' | 'direct'>('preview');
  const [showTranslations, setShowTranslations] = useState(true);
  const [hiddenTransMsgIds, setHiddenTransMsgIds] = useState<Record<number, boolean>>({});
  const [adhocTranslations, setAdhocTranslations] = useState<Record<number, string>>({});
  const [translatingMsgIds, setTranslatingMsgIds] = useState<Record<number, boolean>>({});

  // Triple-Mode Composer ('reply' vs 'manual' vs 'whisper') + Quote Reply
  const [composerMode, setComposerMode] = useState<'reply' | 'manual' | 'whisper'>('reply');
  const [quotedMsg, setQuotedMsg] = useState<{
    id: number;
    sender: string;
    text: string;
  } | null>(null);

  const [search, setSearch] = useState('');
  const [draftByContact, setDraftByContact] = useState<Record<number, string>>({});
  const [whisperDraftByContact, setWhisperDraftByContact] = useState<Record<number, string>>({});
  const draftByContactRef = useRef<Record<number, string>>({});
  const whisperDraftByContactRef = useRef<Record<number, string>>({});
  draftByContactRef.current = draftByContact;
  whisperDraftByContactRef.current = whisperDraftByContact;
  const [previewTranslated, setPreviewTranslated] = useState('');
  const [translating, setTranslating] = useState(false);

  // Optimistic UI & client-side sequential send queues
  const [optimisticOutbounds, setOptimisticOutbounds] = useState<OptimisticOutboundItem[]>([]);
  const [optimisticWhispers, setOptimisticWhispers] = useState<OptimisticWhisperItem[]>([]);
  const optimisticOutboundsRef = useRef<OptimisticOutboundItem[]>([]);
  const optimisticWhispersRef = useRef<OptimisticWhisperItem[]>([]);
  const nextTempIdRef = useRef(-1);
  const outboundQueueRef = useRef<OptimisticOutboundItem[]>([]);
  const outboundWorkerBusyRef = useRef(false);
  const whisperQueueRef = useRef<OptimisticWhisperItem[]>([]);
  const whisperWorkerBusyRef = useRef(false);
  const clientKeyByMsgIdRef = useRef<Map<number, string>>(new Map());
  const clientKeyByFollowUpIdRef = useRef<Map<number, string>>(new Map());
  const recentConfirmedMsgsRef = useRef<Map<number, RecentConfirmedEntry<TimelineMessage>[]>>(new Map());
  const recentConfirmedFollowUpsRef = useRef<Map<number, RecentConfirmedEntry<ContactFollowUp>[]>>(new Map());
  const syncEpochRef = useRef(0);
  const contactsReqSeqRef = useRef(0);
  const inboxTreeReqSeqRef = useRef(0);
  const latestContactMsgMetaRef = useRef<Map<number, { tsMs: number; msgId: number }>>(new Map());
  const recentContactSummaryRef = useRef<Map<number, AuthoritativeContactSummary>>(new Map());
  const lastUnreadMutationEpochRef = useRef<Map<number, number>>(new Map());
  const seenRealtimeMsgStateRef = useRef<Map<number, SeenRealtimeMsgEntry>>(new Map());
  const contactsUnreadReconcileTimerRef = useRef<number | null>(null);
  const contactsUnreadReconcileArmedAtRef = useRef<number>(0);
  const lastContactReadEpochRef = useRef<Map<number, number>>(new Map());
  const lastInboundEventEpochRef = useRef<Map<number, number>>(new Map());
  const optimisticSummaryBackupRef = useRef<
    Map<number, { tempIds: Set<number>; backup: ContactSummarySnapshot }>
  >(new Map());
  const selectedIdRef = useRef<number | null>(selectedId);
  selectedIdRef.current = selectedId;
  const activeContactRef = useRef<ContactItem | null>(activeContact);
  activeContactRef.current = activeContact;
  const targetLangRef = useRef<string>(targetLang);
  targetLangRef.current = targetLang;
  const previewTranslateSeqRef = useRef(0);
  const translatingReqSeqRef = useRef(0);
  const previewMetaRef = useRef<{
    contactId: number;
    sourceDraft: string;
    targetLang: string;
  } | null>(null);
  const contactsRef = useRef<ContactItem[]>([]);
  contactsRef.current = contacts;
  const timelineReqSeqRef = useRef(0);
  const activeTimelineReqRef = useRef<{
    reqSeq: number;
    contactId: number;
    reqStartEpoch: number;
    startedAtMs: number;
    hadMutation: boolean;
    cacheIncomplete: boolean;
  } | null>(null);
  const timelineReconcileTimerRef = useRef<number | null>(null);
  const timelineReconcileArmedAtRef = useRef<number>(0);
  const timelineReconcilePendingContactIdRef = useRef<number | null>(null);
  const unreconciledLiveMsgIdsRef = useRef<{
    contactId: number | null;
    ids: Map<number, number>;
  }>({ contactId: null, ids: new Map() });
  const legacyAckSyncTimerRef = useRef<number | null>(null);
  const legacyAckSyncPendingContactIdRef = useRef<number | null>(null);
  const isMountedRef = useRef(true);
  const pendingResetContactIdRef = useRef<number | null>(null);
  const autoSelectedContactIdRef = useRef<number | null>(null);
  const loadContactsRef = useRef<() => Promise<void>>(async () => {});
  const loadTimelineRef = useRef<
    (cid: number, resetChannel?: boolean, isReconcile?: boolean) => Promise<void>
  >(async () => {});
  const pendingAckByScopedWaRef = useRef<Map<string, 'sent' | 'delivered' | 'read'>>(new Map());
  const pendingAckByMsgIdRef = useRef<Map<number, 'sent' | 'delivered' | 'read'>>(new Map());
  const blobRevokeTimersRef = useRef<number[]>([]);
  const confirmedColdPairsRef = useRef<Set<string>>(new Set());
  const [pendingColdSend, setPendingColdSend] = useState<
    (OutboundSendSnapshot & {
      contactName: string;
      contactPhone: string;
      channelPhone: string;
      fileName: string;
    }) | null
  >(null);

  const setDraftForContact = useCallback(
    (contactId: number | null | undefined, next: string | ((prev: string) => string)) => {
      if (!contactId) return;
      setDraftByContact((prev) => {
        const cur = prev[contactId] ?? '';
        const val = typeof next === 'function' ? next(cur) : next;
        if (val === cur) return prev;
        const copy = { ...prev };
        if (val === '') {
          delete copy[contactId];
        } else {
          copy[contactId] = val;
        }
        draftByContactRef.current = copy;
        return copy;
      });
    },
    []
  );

  const setWhisperDraftForContact = useCallback(
    (contactId: number | null | undefined, next: string | ((prev: string) => string)) => {
      if (!contactId) return;
      setWhisperDraftByContact((prev) => {
        const cur = prev[contactId] ?? '';
        const val = typeof next === 'function' ? next(cur) : next;
        if (val === cur) return prev;
        const copy = { ...prev };
        if (val === '') {
          delete copy[contactId];
        } else {
          copy[contactId] = val;
        }
        whisperDraftByContactRef.current = copy;
        return copy;
      });
    },
    []
  );

  const draft = selectedId ? (draftByContact[selectedId] ?? '') : '';
  const whisperDraft = selectedId ? (whisperDraftByContact[selectedId] ?? '') : '';

  const setDraft = useCallback(
    (next: string | ((prev: string) => string)) => {
      setDraftForContact(selectedIdRef.current, next);
    },
    [setDraftForContact]
  );

  const setWhisperDraft = useCallback(
    (next: string | ((prev: string) => string)) => {
      setWhisperDraftForContact(selectedIdRef.current, next);
    },
    [setWhisperDraftForContact]
  );

  const invalidatePreviewTranslation = useCallback(() => {
    ++previewTranslateSeqRef.current;
    translatingReqSeqRef.current = previewTranslateSeqRef.current;
    setTranslating(false);
    setPreviewTranslated('');
    previewMetaRef.current = null;
  }, []);

  useEffect(() => {
    setPendingColdSend(null);
    setActiveInboxContactId(selectedId);
  }, [selectedId, setActiveInboxContactId]);

  useEffect(() => {
    return () => {
      setActiveInboxContactId(null);
      setActiveInboxContext(null);
    };
  }, [setActiveInboxContactId, setActiveInboxContext]);

  useEffect(() => {
    if (quickScope !== 'unread') {
      setUnreadScopeRetainedId(null);
    }
  }, [quickScope]);

  const clearContactsUnreadReconcileTimer = useCallback(() => {
    if (contactsUnreadReconcileTimerRef.current !== null) {
      window.clearTimeout(contactsUnreadReconcileTimerRef.current);
      contactsUnreadReconcileTimerRef.current = null;
    }
    contactsUnreadReconcileArmedAtRef.current = 0;
  }, []);

  const clearTimelineReconcileTimer = useCallback(() => {
    if (timelineReconcileTimerRef.current !== null) {
      window.clearTimeout(timelineReconcileTimerRef.current);
      timelineReconcileTimerRef.current = null;
    }
    timelineReconcileArmedAtRef.current = 0;
  }, []);

  const clearLegacyAckSyncTimer = useCallback(() => {
    if (legacyAckSyncTimerRef.current !== null) {
      window.clearTimeout(legacyAckSyncTimerRef.current);
      legacyAckSyncTimerRef.current = null;
    }
    legacyAckSyncPendingContactIdRef.current = null;
  }, []);

  const clearTimelineReconcileState = useCallback(() => {
    clearTimelineReconcileTimer();
    clearLegacyAckSyncTimer();
    timelineReconcilePendingContactIdRef.current = null;
    unreconciledLiveMsgIdsRef.current = { contactId: null, ids: new Map() };
  }, [clearTimelineReconcileTimer, clearLegacyAckSyncTimer]);

  const recordUnreconciledMsgId = useCallback((contactId: number, msgId?: number) => {
    if (!contactId || !msgId || msgId <= 0) return;
    if (unreconciledLiveMsgIdsRef.current.contactId !== contactId) {
      unreconciledLiveMsgIdsRef.current = { contactId, ids: new Map() };
    }
    unreconciledLiveMsgIdsRef.current.ids.set(msgId, ++syncEpochRef.current);
  }, []);

  const scheduleTimelineReconcile = useCallback((contactId: number) => {
    if (!isMountedRef.current || !contactId || selectedIdRef.current !== contactId) {
      return;
    }
    timelineReconcilePendingContactIdRef.current = contactId;
    const nowMs = Date.now();
    if (timelineReconcileArmedAtRef.current === 0) {
      timelineReconcileArmedAtRef.current = nowMs;
    }
    const elapsed = nowMs - timelineReconcileArmedAtRef.current;
    const delay = Math.min(
      TIMELINE_RECONCILE_QUIET_MS,
      Math.max(0, TIMELINE_RECONCILE_MAX_WAIT_MS - elapsed)
    );
    if (timelineReconcileTimerRef.current !== null) {
      window.clearTimeout(timelineReconcileTimerRef.current);
    }
    timelineReconcileTimerRef.current = window.setTimeout(() => {
      timelineReconcileTimerRef.current = null;
      timelineReconcileArmedAtRef.current = 0;
      if (!isMountedRef.current || selectedIdRef.current !== contactId) {
        return;
      }
      if (activeTimelineReqRef.current?.contactId === contactId) {
        return;
      }
      void loadTimelineRef.current(contactId, false, true);
    }, delay);
  }, []);

  const scheduleBoundedLegacyAckSync = useCallback((contactId: number) => {
    if (!isMountedRef.current || !contactId || selectedIdRef.current !== contactId) {
      return;
    }
    if (activeTimelineReqRef.current?.contactId === contactId) {
      legacyAckSyncPendingContactIdRef.current = contactId;
      return;
    }
    if (timelineReconcileTimerRef.current !== null || legacyAckSyncTimerRef.current !== null) {
      return;
    }
    legacyAckSyncTimerRef.current = window.setTimeout(() => {
      legacyAckSyncTimerRef.current = null;
      if (!isMountedRef.current || selectedIdRef.current !== contactId) {
        return;
      }
      if (activeTimelineReqRef.current?.contactId === contactId) {
        legacyAckSyncPendingContactIdRef.current = contactId;
        return;
      }
      void loadTimelineRef.current(contactId, false);
    }, LEGACY_ACK_SYNC_DELAY_MS);
  }, []);

  const markTimelineReqMutated = useCallback(
    (contactId: number, markIncomplete = false, liveMsgId?: number) => {
      const tracker = activeTimelineReqRef.current;
      if (tracker && (contactId <= 0 || tracker.contactId === contactId)) {
        tracker.hadMutation = true;
        if (markIncomplete) {
          tracker.cacheIncomplete = true;
        }
        recordUnreconciledMsgId(tracker.contactId, liveMsgId);
        return;
      }
      if (contactId > 0 && timelineReconcilePendingContactIdRef.current === contactId) {
        recordUnreconciledMsgId(contactId, liveMsgId);
        if (timelineReconcileTimerRef.current !== null) {
          scheduleTimelineReconcile(contactId);
        }
      }
    },
    [recordUnreconciledMsgId, scheduleTimelineReconcile]
  );

  const markTimelineReqCacheEvicted = useCallback(
    (evictedContactId: number, evictedEntries: RecentConfirmedEntry<TimelineMessage>[]) => {
      const tracker = activeTimelineReqRef.current;
      if (!tracker || tracker.contactId !== evictedContactId) {
        return;
      }
      let sawInFlight = false;
      for (const entry of evictedEntries) {
        if (entry.confirmedEpoch > tracker.reqStartEpoch) {
          sawInFlight = true;
          recordUnreconciledMsgId(evictedContactId, entry.item.id);
        }
      }
      if (sawInFlight) {
        tracker.hadMutation = true;
        tracker.cacheIncomplete = true;
      }
    },
    [recordUnreconciledMsgId]
  );

  const scheduleContactsUnreadReconcile = useCallback(() => {
    const nowMs = Date.now();
    if (contactsUnreadReconcileArmedAtRef.current === 0) {
      contactsUnreadReconcileArmedAtRef.current = nowMs;
    }
    const elapsed = nowMs - contactsUnreadReconcileArmedAtRef.current;
    const delay = Math.min(
      CONTACTS_UNREAD_RECONCILE_DELAY_MS,
      Math.max(0, CONTACTS_UNREAD_RECONCILE_MAX_WAIT_MS - elapsed)
    );
    if (contactsUnreadReconcileTimerRef.current !== null) {
      window.clearTimeout(contactsUnreadReconcileTimerRef.current);
    }
    contactsUnreadReconcileTimerRef.current = window.setTimeout(() => {
      contactsUnreadReconcileTimerRef.current = null;
      contactsUnreadReconcileArmedAtRef.current = 0;
      if (!isMountedRef.current) return;
      void loadContactsRef.current();
    }, delay);
  }, []);

  const clearLocalContactUnread = useCallback((contactId: number) => {
    if (!contactId) return;
    const readEpoch = ++syncEpochRef.current;
    lastContactReadEpochRef.current.set(contactId, readEpoch);
    lastUnreadMutationEpochRef.current.set(contactId, readEpoch);
    setContacts((prev) =>
      prev.some((c) => c.id === contactId && (c.unread_count || 0) > 0)
        ? prev.map((c) => (c.id === contactId ? { ...c, unread_count: 0 } : c))
        : prev
    );
  }, []);

  const markContactReadRemote = useCallback(
    async (contactId: number) => {
      if (!contactId) return;
      clearLocalContactUnread(contactId);
      try {
        await apiFetch(`/api/v1/contacts/${contactId}/read`, { method: 'POST' });
      } catch {
        // ignore
      }
    },
    [clearLocalContactUnread]
  );

  const updateOptimisticOutbounds = (
    updater: (prev: OptimisticOutboundItem[]) => OptimisticOutboundItem[]
  ) => {
    const next = updater(optimisticOutboundsRef.current);
    optimisticOutboundsRef.current = next;
    setOptimisticOutbounds(next);
  };

  const updateOptimisticWhispers = (
    updater: (prev: OptimisticWhisperItem[]) => OptimisticWhisperItem[]
  ) => {
    const next = updater(optimisticWhispersRef.current);
    optimisticWhispersRef.current = next;
    setOptimisticWhispers(next);
  };

  useEffect(() => {
    isMountedRef.current = true;
    return () => {
      isMountedRef.current = false;
      ++timelineReqSeqRef.current;
      ++contactsReqSeqRef.current;
      ++inboxTreeReqSeqRef.current;
      activeTimelineReqRef.current = null;
      clearContactsUnreadReconcileTimer();
      clearTimelineReconcileState();
      if (historyRefreshTimerRef.current !== null) {
        window.clearTimeout(historyRefreshTimerRef.current);
        historyRefreshTimerRef.current = null;
      }
      for (const t of blobRevokeTimersRef.current) {
        window.clearTimeout(t);
      }
      for (const item of optimisticOutboundsRef.current) {
        if (item.localBlobUrl) {
          URL.revokeObjectURL(item.localBlobUrl);
        }
      }
    };
  }, []);

  // Inline display_name & email edit + auto-saving notes
  const [editingName, setEditingName] = useState(false);
  const [nameDraft, setNameDraft] = useState('');
  const [editingEmail, setEditingEmail] = useState(false);
  const [emailDraft, setEmailDraft] = useState('');
  const [notesDraft, setNotesDraft] = useState('');
  const [notesSaveState, setNotesSaveState] = useState<'idle' | 'saving' | 'saved'>('idle');
  const notesDebounceRef = useRef<number | null>(null);
  const loadedNotesContactIdRef = useRef<number | null>(null);

  // Right Drawer Tabs, Follow-Up Filter & Accordion Sections
  const [rightDrawerTab, setRightDrawerTab] = useState<RightDrawerTab>('profile');
  const [followUpFilter, setFollowUpFilter] = useState<FollowUpFilterType>('manual');
  const [accOpen, setAccOpen] = useState<Record<AccordionKey, boolean>>({
    contact: true,
    basic: true,
    notes: true,
    tags: true,
  });

  const [poolBusy, setPoolBusy] = useState(false);
  const [poolMenuOpen, setPoolMenuOpen] = useState(false);
  const [poolReleaseOwner, setPoolReleaseOwner] = useState(false);
  const poolMenuRef = useRef<HTMLDivElement | null>(null);

  // Explicit CRM archive / enroll modal
  const [enrollModalOpen, setEnrollModalOpen] = useState(false);
  const [enrollNameDraft, setEnrollNameDraft] = useState('');
  const [enrollStageDraft, setEnrollStageDraft] = useState('');
  const [enrollingCrm, setEnrollingCrm] = useState(false);

  // Long message expand/collapse
  const [expandedMsgIds, setExpandedMsgIds] = useState<Record<number, boolean>>({});

  // Media staging, drag-and-drop & Lightbox
  const [stagedFile, setStagedFile] = useState<File | null>(null);
  const stagedFileRef = useRef<File | null>(null);
  stagedFileRef.current = stagedFile;
  const [stagedPreviewUrl, setStagedPreviewUrl] = useState<string>('');
  const [stagedVideoPreviewFailed, setStagedVideoPreviewFailed] = useState(false);
  const [mediaLoadFailedIds, setMediaLoadFailedIds] = useState<Record<number, boolean>>({});
  const [isDraggingFile, setIsDraggingFile] = useState(false);
  const [lightboxUrl, setLightboxUrl] = useState<string | null>(null);
  const fileInputRef = useRef<HTMLInputElement | null>(null);
  const dragDepthRef = useRef(0);

  const [teamUsers, setTeamUsers] = useState<User[]>([]);
  const [groupCollaborators, setGroupCollaborators] = useState<GroupCollaboratorBrief[]>([]);
  const [groupCollabUserIds, setGroupCollabUserIds] = useState<number[]>([]);
  const [groupPrivJoinedIds, setGroupPrivJoinedIds] = useState<number[]>([]);
  const [groupParticipantIds, setGroupParticipantIds] = useState<number[]>([]);
  const [collabMenuOpen, setCollabMenuOpen] = useState(false);
  const [collabSaving, setCollabSaving] = useState(false);
  const collabMenuRef = useRef<HTMLDivElement | null>(null);
  const [clockTick, setClockTick] = useState(0);
  const timelineScrollRef = useRef<HTMLDivElement | null>(null);
  const renderedContactIdRef = useRef<number | null>(null);
  const prevTimelineTailKeyRef = useRef<string>('');
  const isNearBottomRef = useRef<boolean>(true);
  const forceScrollBottomRef = useRef<boolean>(false);
  const lastScrollTopRef = useRef<number>(0);
  const pendingPrependAnchorRef = useRef<{
    contactId: number;
    prevScrollHeight: number;
    prevScrollTop: number;
  } | null>(null);
  const historyRefreshTimerRef = useRef<number | null>(null);

  const handleTimelineScroll = () => {
    const el = timelineScrollRef.current;
    if (!el) return;
    const distanceFromBottom = el.scrollHeight - el.scrollTop - el.clientHeight;
    if (distanceFromBottom <= 96) {
      isNearBottomRef.current = true;
    } else if (el.scrollTop < lastScrollTopRef.current - 2) {
      isNearBottomRef.current = false;
    }
    lastScrollTopRef.current = el.scrollTop;
  };

  const handleTimelineImageLoad = () => {
    const el = timelineScrollRef.current;
    if (!el || !isNearBottomRef.current) return;
    el.scrollTop = el.scrollHeight;
    lastScrollTopRef.current = el.scrollTop;
  };

  useEffect(() => {
    const timer = window.setInterval(() => setClockTick((n) => n + 1), 30000);
    return () => window.clearInterval(timer);
  }, []);

  useEffect(() => {
    if (!lightboxUrl) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setLightboxUrl(null);
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [lightboxUrl]);

  useEffect(() => {
    if (
      !filterPopoverOpen &&
      !headerStageMenuOpen &&
      !headerTagMenuOpen &&
      !quickSnippetOpen &&
      !composerEmojiOpen &&
      reactionPickerMsgId === null &&
      !langMenuOpen &&
      !poolMenuOpen &&
      !collabMenuOpen
    ) {
      return;
    }
    const onDocMouseDown = (e: MouseEvent) => {
      const target = e.target as Node;
      if (filterPopoverRef.current && !filterPopoverRef.current.contains(target)) {
        setFilterPopoverOpen(false);
      }
      if (headerStageMenuRef.current && !headerStageMenuRef.current.contains(target)) {
        setHeaderStageMenuOpen(false);
      }
      if (headerTagMenuRef.current && !headerTagMenuRef.current.contains(target)) {
        setHeaderTagMenuOpen(false);
      }
      if (quickSnippetRef.current && !quickSnippetRef.current.contains(target)) {
        setQuickSnippetOpen(false);
      }
      if (composerEmojiRef.current && !composerEmojiRef.current.contains(target)) {
        setComposerEmojiOpen(false);
      }
      if (reactionPickerMsgId !== null) {
        setReactionPickerMsgId(null);
      }
      if (langMenuRef.current && !langMenuRef.current.contains(target)) {
        setLangMenuOpen(false);
      }
      if (poolMenuRef.current && !poolMenuRef.current.contains(target)) {
        setPoolMenuOpen(false);
      }
      if (collabMenuRef.current && !collabMenuRef.current.contains(target)) {
        setCollabMenuOpen(false);
      }
    };
    const onEsc = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setFilterPopoverOpen(false);
        setHeaderStageMenuOpen(false);
        setHeaderTagMenuOpen(false);
        setQuickSnippetOpen(false);
        setComposerEmojiOpen(false);
        setReactionPickerMsgId(null);
        setLangMenuOpen(false);
        setPoolMenuOpen(false);
        setCollabMenuOpen(false);
      }
    };
    document.addEventListener('mousedown', onDocMouseDown);
    window.addEventListener('keydown', onEsc);
    return () => {
      document.removeEventListener('mousedown', onDocMouseDown);
      window.removeEventListener('keydown', onEsc);
    };
  }, [
    filterPopoverOpen,
    headerStageMenuOpen,
    headerTagMenuOpen,
    quickSnippetOpen,
    composerEmojiOpen,
    reactionPickerMsgId,
    langMenuOpen,
    poolMenuOpen,
    collabMenuOpen,
  ]);

  useEffect(() => {
    if (langMenuOpen) {
      window.requestAnimationFrame(() => langSearchInputRef.current?.focus());
    }
  }, [langMenuOpen]);

  useEffect(() => {
    if (stageFilterKey && !stageDict.some((s) => s.key === stageFilterKey)) {
      setStageFilterKey(null);
    }
  }, [stageDict, stageFilterKey]);

  useEffect(() => {
    if (
      tagFilterLabel &&
      !tagDict.some((t) => t.label === tagFilterLabel) &&
      !contacts.some((c) => (c.tags || []).includes(tagFilterLabel))
    ) {
      setTagFilterLabel(null);
    }
  }, [tagDict, contacts, tagFilterLabel]);

  const clearStagedFile = () => {
    if (stagedPreviewUrl) {
      URL.revokeObjectURL(stagedPreviewUrl);
    }
    setStagedFile(null);
    setStagedPreviewUrl('');
    setStagedVideoPreviewFailed(false);
    if (fileInputRef.current) {
      fileInputRef.current.value = '';
    }
  };

  const stageNewFile = (file: File) => {
    if (file.size > 100 * 1024 * 1024) {
      toast.error('单个附件体积不能超过 100MB');
      return;
    }
    if (stagedPreviewUrl) {
      URL.revokeObjectURL(stagedPreviewUrl);
    }
    setStagedFile(file);
    setStagedVideoPreviewFailed(false);
    const kind = classifyClientFile(file);
    if (kind === 'image' || kind === 'video' || kind === 'audio') {
      setStagedPreviewUrl(URL.createObjectURL(file));
    } else {
      setStagedPreviewUrl('');
    }
  };

  const loadInboxTree = async () => {
    const reqSeq = ++inboxTreeReqSeqRef.current;
    try {
      const res = await apiFetch<InboxTreeResponse>('/api/v1/inbox/tree');
      if (!isMountedRef.current || reqSeq !== inboxTreeReqSeqRef.current) return;
      setTreeData(res);
    } catch {
      // ignore
    }
  };

  const loadContacts = async () => {
    clearContactsUnreadReconcileTimer();
    const reqSeq = ++contactsReqSeqRef.current;
    const reqStartEpoch = ++syncEpochRef.current;
    try {
      const [contactsRes] = await Promise.all([
        apiFetch<{ contacts: ContactItem[] }>('/api/v1/contacts'),
        loadInboxTree(),
      ]);
      if (!isMountedRef.current || reqSeq !== contactsReqSeqRef.current) {
        return;
      }

      const curSelected = selectedIdRef.current;
      const isActivelyAckedSelected =
        Boolean(curSelected) && autoSelectedContactIdRef.current !== curSelected;
      const curLiveById = new Map<number, ContactItem>();
      for (const existing of contactsRef.current) {
        curLiveById.set(existing.id, existing);
      }

      const nextMeta = new Map(latestContactMsgMetaRef.current);
      const activeIds = new Set<number>();
      const bumpedMeta = new Map<number, { tsMs: number; msgId: number; eventEpoch: number }>();
      const unreadConflictIds = new Set<number>();
      const optimisticLiveSummaryIds = new Set<number>();

      const nextContacts = contactsRes.contacts.map((raw) => {
        activeIds.add(raw.id);
        const serverTs = parseTimeMs(raw.last_msg_sent_at);
        const prevMeta = nextMeta.get(raw.id);
        const recentSummary = recentContactSummaryRef.current.get(raw.id);

        const serverStrictlyNewerThanSummary =
          Boolean(recentSummary) && recentSummary!.tsMs > 0 && serverTs > recentSummary!.tsMs;
        const shouldProtectSummary = Boolean(
          recentSummary &&
            recentSummary.eventEpoch > reqStartEpoch &&
            !serverStrictlyNewerThanSummary
        );

        let merged: ContactItem = { ...raw };
        if (shouldProtectSummary && recentSummary) {
          merged = {
            ...merged,
            is_group: Boolean(merged.is_group || recentSummary.isGroup),
            qual_status: recentSummary.qualStatus || merged.qual_status,
            ai_takeover:
              recentSummary.aiTakeover !== undefined
                ? recentSummary.aiTakeover
                : merged.ai_takeover,
            last_msg_preview: recentSummary.last_msg_preview,
            last_msg_direction: recentSummary.last_msg_direction,
            last_msg_at: recentSummary.last_msg_at || merged.last_msg_at,
            last_msg_sent_at: recentSummary.last_msg_sent_at || merged.last_msg_sent_at,
            unreplied_minutes:
              recentSummary.unreplied_minutes !== undefined
                ? recentSummary.unreplied_minutes
                : merged.unreplied_minutes,
            last_channel_mode: recentSummary.last_channel_mode || merged.last_channel_mode,
            last_channel_type: recentSummary.last_channel_type || merged.last_channel_type,
            has_shared_main: Boolean(merged.has_shared_main || recentSummary.hasSharedMain),
            has_private_channel: Boolean(
              merged.has_private_channel || recentSummary.hasPrivateChannel
            ),
            has_waba_api: Boolean(merged.has_waba_api || recentSummary.hasWabaApi),
          };
          nextMeta.set(raw.id, { tsMs: recentSummary.tsMs, msgId: recentSummary.msgId });
          bumpedMeta.set(raw.id, {
            tsMs: recentSummary.tsMs,
            msgId: recentSummary.msgId,
            eventEpoch: recentSummary.eventEpoch,
          });
        } else {
          if (recentSummary && recentSummary.eventEpoch <= reqStartEpoch) {
            recentContactSummaryRef.current.delete(raw.id);
          }

          const optEntry = optimisticSummaryBackupRef.current.get(raw.id);
          if (optEntry && optEntry.tempIds.size > 0) {
            const serverAdvancedPastPreOpt =
              serverTs > (prevMeta?.tsMs || 0) &&
              serverTs > parseTimeMs(optEntry.backup.last_msg_sent_at);
            if (serverAdvancedPastPreOpt) {
              optimisticSummaryBackupRef.current.delete(raw.id);
            } else {
              optimisticLiveSummaryIds.add(raw.id);
              optEntry.backup = {
                last_msg_preview: raw.last_msg_preview,
                last_msg_direction: raw.last_msg_direction,
                last_msg_at: raw.last_msg_at,
                last_msg_sent_at: raw.last_msg_sent_at,
                unreplied_minutes: raw.unreplied_minutes,
                last_channel_mode: raw.last_channel_mode,
                last_channel_type: raw.last_channel_type,
              };
              const live = curLiveById.get(raw.id);
              if (live) {
                merged = {
                  ...merged,
                  last_msg_preview: live.last_msg_preview,
                  last_msg_direction: live.last_msg_direction,
                  last_msg_at: live.last_msg_at,
                  unreplied_minutes: live.unreplied_minutes,
                };
              }
            }
          }

          if (serverTs > 0) {
            nextMeta.set(raw.id, {
              tsMs: serverTs,
              msgId: prevMeta && prevMeta.tsMs === serverTs ? prevMeta.msgId : 0,
            });
          } else {
            nextMeta.delete(raw.id);
          }
        }

        const lastUnreadMutationEpoch = lastUnreadMutationEpochRef.current.get(raw.id) || 0;
        if (isActivelyAckedSelected && raw.id === curSelected) {
          merged.unread_count = 0;
        } else if (lastUnreadMutationEpoch > reqStartEpoch) {
          unreadConflictIds.add(raw.id);
        } else {
          merged.unread_count = raw.unread_count || 0;
          if (merged.unread_count > 0) {
            const prevInEpoch = lastInboundEventEpochRef.current.get(raw.id) || 0;
            if (reqStartEpoch > prevInEpoch) {
              lastInboundEventEpochRef.current.set(raw.id, reqStartEpoch);
            }
          }
        }

        return merged;
      });

      for (const cid of Array.from(nextMeta.keys())) {
        if (!activeIds.has(cid)) nextMeta.delete(cid);
      }
      for (const cid of Array.from(recentContactSummaryRef.current.keys())) {
        if (!activeIds.has(cid)) recentContactSummaryRef.current.delete(cid);
      }
      for (const cid of Array.from(lastUnreadMutationEpochRef.current.keys())) {
        if (!activeIds.has(cid)) lastUnreadMutationEpochRef.current.delete(cid);
      }
      for (const [mid, entry] of Array.from(seenRealtimeMsgStateRef.current.entries())) {
        if (!activeIds.has(entry.contactId)) {
          seenRealtimeMsgStateRef.current.delete(mid);
          continue;
        }
        if (
          !unreadConflictIds.has(entry.contactId) &&
          entry.direction === 'out' &&
          !entry.correctionApplied &&
          entry.outboundSeenEpoch > 0 &&
          entry.outboundSeenEpoch <= reqStartEpoch
        ) {
          entry.correctionApplied = true;
        }
      }
      for (const cid of Array.from(recentConfirmedMsgsRef.current.keys())) {
        if (!activeIds.has(cid)) recentConfirmedMsgsRef.current.delete(cid);
      }
      for (const cid of Array.from(recentConfirmedFollowUpsRef.current.keys())) {
        if (!activeIds.has(cid)) recentConfirmedFollowUpsRef.current.delete(cid);
      }
      for (const cid of Array.from(lastContactReadEpochRef.current.keys())) {
        if (!activeIds.has(cid)) lastContactReadEpochRef.current.delete(cid);
      }
      for (const cid of Array.from(lastInboundEventEpochRef.current.keys())) {
        if (!activeIds.has(cid)) lastInboundEventEpochRef.current.delete(cid);
      }
      for (const cid of Array.from(optimisticSummaryBackupRef.current.keys())) {
        if (!activeIds.has(cid)) optimisticSummaryBackupRef.current.delete(cid);
      }

      let orderedContacts = nextContacts;
      if (bumpedMeta.size > 0) {
        const pinnedBumped = nextContacts
          .filter((c) => c.is_pinned && bumpedMeta.has(c.id))
          .sort((a, b) => {
            const ma = bumpedMeta.get(a.id)!;
            const mb = bumpedMeta.get(b.id)!;
            if (mb.tsMs !== ma.tsMs) return mb.tsMs - ma.tsMs;
            if (mb.msgId !== ma.msgId) return mb.msgId - ma.msgId;
            return mb.eventEpoch - ma.eventEpoch;
          });
        const pinnedRest = nextContacts.filter((c) => c.is_pinned && !bumpedMeta.has(c.id));
        const unpinnedBumped = nextContacts
          .filter((c) => !c.is_pinned && bumpedMeta.has(c.id))
          .sort((a, b) => {
            const ma = bumpedMeta.get(a.id)!;
            const mb = bumpedMeta.get(b.id)!;
            if (mb.tsMs !== ma.tsMs) return mb.tsMs - ma.tsMs;
            if (mb.msgId !== ma.msgId) return mb.msgId - ma.msgId;
            return mb.eventEpoch - ma.eventEpoch;
          });
        const unpinnedRest = nextContacts.filter((c) => !c.is_pinned && !bumpedMeta.has(c.id));
        orderedContacts = [...pinnedBumped, ...pinnedRest, ...unpinnedBumped, ...unpinnedRest];
      }

      latestContactMsgMetaRef.current = nextMeta;
      if (unreadConflictIds.size === 0 && optimisticLiveSummaryIds.size === 0) {
        setContacts(orderedContacts);
      } else {
        setContacts((prevContacts) => {
          const prevById = new Map<number, ContactItem>();
          for (const existing of prevContacts) {
            prevById.set(existing.id, existing);
          }
          return orderedContacts.map((item) => {
            const live = prevById.get(item.id);
            if (!live) return item;
            let patched = item;
            if (unreadConflictIds.has(item.id)) {
              patched = {
                ...patched,
                unread_count: live.unread_count,
              };
            }
            if (optimisticLiveSummaryIds.has(item.id)) {
              patched = {
                ...patched,
                last_msg_preview: live.last_msg_preview,
                last_msg_direction: live.last_msg_direction,
                last_msg_at: live.last_msg_at,
                unreplied_minutes: live.unreplied_minutes,
              };
            }
            return patched;
          });
        });
      }
      if (unreadConflictIds.size > 0) {
        scheduleContactsUnreadReconcile();
      }
      if (curSelected && !orderedContacts.some((c) => c.id === curSelected)) {
        ++timelineReqSeqRef.current;
        activeTimelineReqRef.current = null;
        clearTimelineReconcileState();
        autoSelectedContactIdRef.current = null;
        selectedIdRef.current = null;
        setSelectedId(null);
        setActiveContact(null);
        setMessages([]);
        setFollowUps([]);
        setGroupCollaborators([]);
        setGroupCollabUserIds([]);
        setGroupPrivJoinedIds([]);
        setGroupParticipantIds([]);
      } else if (!curSelected && orderedContacts.length > 0) {
        const firstId = orderedContacts[0].id;
        autoSelectedContactIdRef.current = firstId;
        selectedIdRef.current = firstId;
        setSelectedId(firstId);
      }
    } catch {
      // ignore
    }
  };

  const loadTimeline = async (contactId: number, resetChannel = false, isReconcile = false) => {
    if (!isMountedRef.current || !contactId || selectedIdRef.current !== contactId) {
      return;
    }
    clearTimelineReconcileTimer();
    clearLegacyAckSyncTimer();
    if (!isReconcile && timelineReconcilePendingContactIdRef.current !== contactId) {
      timelineReconcilePendingContactIdRef.current = null;
      if (
        unreconciledLiveMsgIdsRef.current.contactId !== null &&
        unreconciledLiveMsgIdsRef.current.contactId !== contactId
      ) {
        unreconciledLiveMsgIdsRef.current = { contactId: null, ids: new Map() };
      }
    }
    if (resetChannel) {
      pendingResetContactIdRef.current = contactId;
    }
    const isAutoPeek = autoSelectedContactIdRef.current === contactId;
    const reqSeq = ++timelineReqSeqRef.current;
    const reqStartEpoch = ++syncEpochRef.current;
    activeTimelineReqRef.current = {
      reqSeq,
      contactId,
      reqStartEpoch,
      startedAtMs: Date.now(),
      hadMutation: false,
      cacheIncomplete: false,
    };
    try {
      const res = await apiFetch<{
        contact: ContactItem;
        has_shared_main: boolean;
        has_private_channel: boolean;
        has_waba_api?: boolean;
        identities: ContactIdentity[];
        messages: TimelineMessage[];
        sendable_channels: WAChannel[];
        default_channel_id: number;
        channel_windows: ChannelWindowMeta[];
        history_sync?: HistorySyncMeta;
        follow_ups: ContactFollowUp[];
        inferred_lang: string;
        collaborators?: GroupCollaboratorBrief[];
        collaborator_user_ids?: number[];
        private_joined_user_ids?: number[];
        participant_user_ids?: number[];
      }>(`/api/v1/contacts/${contactId}/timeline${isAutoPeek ? '?peek=1' : ''}`);
      if (!isMountedRef.current || selectedIdRef.current !== contactId || reqSeq !== timelineReqSeqRef.current) {
        return;
      }
      const tracker =
        activeTimelineReqRef.current && activeTimelineReqRef.current.reqSeq === reqSeq
          ? activeTimelineReqRef.current
          : null;
      if (tracker) {
        activeTimelineReqRef.current = null;
      }
      const isSameRenderedContact = activeContactRef.current?.id === contactId;

      if (!isAutoPeek && autoSelectedContactIdRef.current !== contactId) {
        clearLocalContactUnread(contactId);
      }
      const shouldReset = resetChannel || pendingResetContactIdRef.current === contactId;
      if (shouldReset) {
        pendingResetContactIdRef.current = null;
      }

      const nowMs = Date.now();
      const cachedMsgs = recentConfirmedMsgsRef.current.get(contactId) || [];
      const hasExpiredInFlightEntry = cachedMsgs.some(
        (entry) =>
          entry.confirmedEpoch > reqStartEpoch &&
          nowMs - entry.confirmedAtMs > RECENT_CONFIRMED_TTL_MS
      );
      const cacheIncomplete =
        Boolean(tracker?.cacheIncomplete) ||
        hasExpiredInFlightEntry ||
        Boolean(tracker?.hadMutation && nowMs - tracker.startedAtMs > RECENT_CONFIRMED_TTL_MS);

      const recentSummary = recentContactSummaryRef.current.get(contactId);
      const protectTimelineHeader = Boolean(
        recentSummary && recentSummary.eventEpoch > reqStartEpoch
      );
      const nextActiveContact: ContactItem =
        protectTimelineHeader && recentSummary
          ? {
              ...res.contact,
              is_group: Boolean(res.contact.is_group || recentSummary.isGroup),
              qual_status: recentSummary.qualStatus || res.contact.qual_status,
              ai_takeover:
                recentSummary.aiTakeover !== undefined
                  ? recentSummary.aiTakeover
                  : res.contact.ai_takeover,
              has_shared_main: Boolean(
                res.contact.has_shared_main || recentSummary.hasSharedMain
              ),
              has_private_channel: Boolean(
                res.contact.has_private_channel || recentSummary.hasPrivateChannel
              ),
              has_waba_api: Boolean(res.contact.has_waba_api || recentSummary.hasWabaApi),
            }
          : res.contact;
      setActiveContact(nextActiveContact);
      setHasSharedMain((prev) =>
        Boolean(
          res.has_shared_main ||
            (protectTimelineHeader && recentSummary?.hasSharedMain) ||
            (cacheIncomplete && isSameRenderedContact && prev)
        )
      );
      setHasPrivateChannel((prev) =>
        Boolean(
          res.has_private_channel ||
            (protectTimelineHeader && recentSummary?.hasPrivateChannel) ||
            (cacheIncomplete && isSameRenderedContact && prev)
        )
      );
      setHasWabaApi((prev) =>
        Boolean(
          res.has_waba_api ||
            (protectTimelineHeader && recentSummary?.hasWabaApi) ||
            (cacheIncomplete && isSameRenderedContact && prev)
        )
      );
      setIdentities(res.identities || []);
      if (!(cacheIncomplete && isSameRenderedContact)) {
        setChannelWindows(res.channel_windows || []);
      }
      setHistorySyncMeta(res.history_sync || null);

      const cachedFus = recentConfirmedFollowUpsRef.current.get(contactId) || [];
      const inFlightNewerFus = cachedFus.filter(
        (entry) =>
          entry.confirmedEpoch > reqStartEpoch &&
          nowMs - entry.confirmedAtMs <= RECENT_CONFIRMED_TTL_MS
      );
      if (inFlightNewerFus.length > 0) {
        recentConfirmedFollowUpsRef.current.set(contactId, inFlightNewerFus);
      } else {
        recentConfirmedFollowUpsRef.current.delete(contactId);
      }
      let nextFollowUps = (res.follow_ups || []).slice(0, MAX_FOLLOWUPS_LIMIT);
      if (inFlightNewerFus.length > 0) {
        const seenFu = new Set(nextFollowUps.map((f) => f.id));
        const missingFus = inFlightNewerFus
          .map((entry) => entry.item)
          .filter((f) => !seenFu.has(f.id));
        if (missingFus.length > 0) {
          nextFollowUps = [...missingFus, ...nextFollowUps]
            .sort((a, b) => {
              const dt = parseTimeMs(b.created_at) - parseTimeMs(a.created_at);
              if (dt !== 0) return dt;
              return b.id - a.id;
            })
            .slice(0, MAX_FOLLOWUPS_LIMIT);
        }
      }
      setFollowUps(nextFollowUps);
      setGroupCollaborators(res.collaborators || []);
      setGroupCollabUserIds(res.collaborator_user_ids || []);
      setGroupPrivJoinedIds(res.private_joined_user_ids || []);
      setGroupParticipantIds(res.participant_user_ids || []);
      if (loadedNotesContactIdRef.current !== res.contact.id) {
        loadedNotesContactIdRef.current = res.contact.id;
        setNotesDraft(res.contact.notes || '');
        setNotesSaveState('idle');
        setEditingName(false);
        setNameDraft(res.contact.display_name || '');
        setEditingEmail(false);
        setEmailDraft(res.contact.email || '');
        setQuotedMsg(null);
        setComposerMode('reply');
        setJidExpandOpen(false);
        setLangMenuOpen(false);
        setLangSearchQuery('');
        invalidatePreviewTranslation();
        setPoolMenuOpen(false);
        setPoolReleaseOwner(false);
        setCollabMenuOpen(false);
      }

      const inFlightNewerMsgs = cachedMsgs.filter(
        (entry) =>
          entry.confirmedEpoch > reqStartEpoch &&
          nowMs - entry.confirmedAtMs <= RECENT_CONFIRMED_TTL_MS
      );
      if (inFlightNewerMsgs.length > 0) {
        recentConfirmedMsgsRef.current.set(contactId, inFlightNewerMsgs);
      } else {
        recentConfirmedMsgsRef.current.delete(contactId);
      }
      const applyCachedOutboundAck = (m: TimelineMessage): TimelineMessage => {
        if (m.direction !== 'out') return m;
        const cachedAck = getCachedOutboundAck(m, Boolean(nextActiveContact.is_group));
        const nextAck = mergeAckStatus(m.ack_status, cachedAck);
        return nextAck !== m.ack_status ? { ...m, ack_status: nextAck } : m;
      };
      let nextMsgs = (res.messages || []).map(applyCachedOutboundAck);
      if (inFlightNewerMsgs.length > 0) {
        const newerById = new Map<number, TimelineMessage>();
        for (const entry of inFlightNewerMsgs) {
          newerById.set(entry.item.id, entry.item);
        }
        const seenMsg = new Set<number>();
        nextMsgs = nextMsgs.map((m) => {
          seenMsg.add(m.id);
          const newer = newerById.get(m.id);
          return newer ? applyCachedOutboundAck(mergeTimelineMessage(m, newer)) : m;
        });
        const missingMsgs = inFlightNewerMsgs
          .map((entry) => applyCachedOutboundAck(entry.item))
          .filter((m) => !seenMsg.has(m.id));
        if (missingMsgs.length > 0) {
          nextMsgs = [...nextMsgs, ...missingMsgs].sort((a, b) => {
            const dt = parseTimeMs(a.sent_at) - parseTimeMs(b.sent_at);
            if (dt !== 0) return dt;
            return a.id - b.id;
          });
        }
      }
      const curUnreconciled =
        unreconciledLiveMsgIdsRef.current.contactId === contactId
          ? unreconciledLiveMsgIdsRef.current.ids
          : null;
      const inFlightLiveMutatedIds = new Set<number>();
      if (curUnreconciled) {
        for (const [mid, epoch] of curUnreconciled.entries()) {
          if (epoch > reqStartEpoch) {
            inFlightLiveMutatedIds.add(mid);
          }
        }
      }
      for (const entry of cachedMsgs) {
        if (entry.confirmedEpoch > reqStartEpoch && entry.item.id > 0) {
          inFlightLiveMutatedIds.add(entry.item.id);
        }
      }
      if (cacheIncomplete && isSameRenderedContact) {
        setMessages((prev) =>
          mergeStaleTimelineWithLiveMessages(
            nextMsgs,
            prev,
            contactId,
            applyCachedOutboundAck,
            inFlightLiveMutatedIds
          )
        );
      } else {
        setMessages(nextMsgs);
      }
      const loadedEpoch = ++syncEpochRef.current;
      let sawUnappliedOutTransition = false;
      for (const m of nextMsgs) {
        if (m.id > 0 && m.direction === 'out') {
          const cur = seenRealtimeMsgStateRef.current.get(m.id);
          if (!cur || cur.direction !== 'out') {
            if (cur && cur.direction === 'in' && !cur.correctionApplied) {
              sawUnappliedOutTransition = true;
            }
            setBoundedSeenRealtimeMsg(seenRealtimeMsgStateRef.current, m.id, {
              contactId,
              direction: 'out',
              inboundState: cur ? cur.inboundState : 'none',
              inboundEpoch: cur ? cur.inboundEpoch : 0,
              outboundSeenEpoch: loadedEpoch,
              correctionApplied: cur ? cur.correctionApplied : false,
            });
          }
        }
      }
      if (
        sawUnappliedOutTransition &&
        (isAutoPeek ||
          (contactsRef.current.find((c) => c.id === contactId)?.unread_count || 0) > 0)
      ) {
        scheduleContactsUnreadReconcile();
      }
      let maxMsgTs = 0;
      let maxMsgId = 0;
      for (const m of nextMsgs) {
        if (m.ack_status === 'blocked') continue;
        const t = parseTimeMs(m.sent_at);
        if (t > maxMsgTs || (t === maxMsgTs && m.id > maxMsgId)) {
          maxMsgTs = t;
          maxMsgId = m.id;
        }
      }
      if (maxMsgTs > 0) {
        const prevMeta = latestContactMsgMetaRef.current.get(contactId);
        if (
          !prevMeta ||
          maxMsgTs > prevMeta.tsMs ||
          (maxMsgTs === prevMeta.tsMs && maxMsgId > prevMeta.msgId)
        ) {
          latestContactMsgMetaRef.current.set(contactId, { tsMs: maxMsgTs, msgId: maxMsgId });
        }
      }
      if (!(cacheIncomplete && isSameRenderedContact)) {
        const nextSendable = res.sendable_channels || [];
        setSendableChannels(nextSendable);
        const stillValid = nextSendable.some((ch) => ch.id === selectedChannelId);
        const reachableFallback = nextSendable.find((ch) => {
          const m = (res.channel_windows || []).find((w) => w.channel_id === ch.id);
          return m ? m.can_reach !== false : true;
        });
        if (shouldReset || !selectedChannelId || !stillValid) {
          setSelectedChannelId(
            res.default_channel_id || reachableFallback?.id || nextSendable[0]?.id || 0
          );
        }
      }
      if (shouldReset && res.inferred_lang) {
        setTargetLang(res.inferred_lang);
      }
      if (cacheIncomplete) {
        timelineReconcilePendingContactIdRef.current = contactId;
        legacyAckSyncPendingContactIdRef.current = null;
        if (curUnreconciled) {
          for (const [mid, epoch] of Array.from(curUnreconciled.entries())) {
            if (epoch <= reqStartEpoch) {
              curUnreconciled.delete(mid);
            }
          }
        }
        if (!isReconcile) {
          void loadTimeline(contactId, false, true);
        } else {
          scheduleTimelineReconcile(contactId);
        }
      } else {
        if (timelineReconcilePendingContactIdRef.current === contactId) {
          timelineReconcilePendingContactIdRef.current = null;
        }
        if (unreconciledLiveMsgIdsRef.current.contactId === contactId) {
          unreconciledLiveMsgIdsRef.current = { contactId: null, ids: new Map() };
        }
        if (legacyAckSyncPendingContactIdRef.current === contactId) {
          legacyAckSyncPendingContactIdRef.current = null;
          scheduleBoundedLegacyAckSync(contactId);
        }
      }
    } catch (err: any) {
      if (activeTimelineReqRef.current?.reqSeq === reqSeq) {
        activeTimelineReqRef.current = null;
      }
      if (!isMountedRef.current) {
        return;
      }
      if (
        (err?.status === 403 || err?.status === 404) &&
        selectedIdRef.current === contactId &&
        reqSeq === timelineReqSeqRef.current
      ) {
        ++timelineReqSeqRef.current;
        activeTimelineReqRef.current = null;
        clearTimelineReconcileState();
        recentConfirmedMsgsRef.current.delete(contactId);
        recentConfirmedFollowUpsRef.current.delete(contactId);
        recentContactSummaryRef.current.delete(contactId);
        autoSelectedContactIdRef.current = null;
        selectedIdRef.current = null;
        setSelectedId(null);
        setActiveContact(null);
        setMessages([]);
        setFollowUps([]);
        setGroupCollaborators([]);
        setGroupCollabUserIds([]);
        setGroupPrivJoinedIds([]);
        setGroupParticipantIds([]);
      } else if (
        reqSeq === timelineReqSeqRef.current &&
        timelineReconcilePendingContactIdRef.current === contactId
      ) {
        timelineReconcilePendingContactIdRef.current = null;
        clearTimelineReconcileTimer();
      }
    }
  };

  loadContactsRef.current = loadContacts;
  loadTimelineRef.current = loadTimeline;

  useEffect(() => {
    loadContacts();
    if (user?.role === 'admin') {
      apiFetch<{ users: User[] }>('/api/v1/users')
        .then((r) => setTeamUsers(r.users.filter((u) => u.is_active)))
        .catch(() => {});
    } else {
      apiFetch<{ users: User[] }>('/api/v1/team/colleagues')
        .then((r) => setTeamUsers(r.users.filter((u) => u.is_active)))
        .catch(() => {});
    }
    apiFetch<{ outbound_translate_mode: 'preview' | 'direct' }>('/api/v1/settings')
      .then((s) => {
        if (s.outbound_translate_mode) setTranslateMode(s.outbound_translate_mode);
      })
      .catch(() => {});
  }, []);

  const ackRank = (s?: string) => (s === 'read' ? 3 : s === 'delivered' ? 2 : s === 'sent' ? 1 : 0);
  const mergeAckStatus = (cur?: string, next?: string) =>
    ackRank(next) >= ackRank(cur) ? next || cur || 'sent' : cur || 'sent';
  const setBoundedPendingAck = <K,>(
    map: Map<K, 'sent' | 'delivered' | 'read'>,
    key: K,
    status: 'sent' | 'delivered' | 'read',
    maxSize = 200
  ): boolean => {
    const prevAck = map.get(key);
    const merged = mergeAckStatus(prevAck, status) as 'sent' | 'delivered' | 'read';
    map.delete(key);
    map.set(key, merged);
    let evicted = false;
    while (map.size > maxSize) {
      const firstKey = map.keys().next().value;
      if (firstKey === undefined) break;
      map.delete(firstKey);
      evicted = true;
    }
    return evicted;
  };
  const isContactGroup = (cid: number): boolean => {
    if (activeContactRef.current?.id === cid) {
      return Boolean(activeContactRef.current.is_group);
    }
    const ct = contactsRef.current.find((c) => c.id === cid);
    return Boolean(ct?.is_group);
  };
  const getCachedOutboundAck = (
    m: TimelineMessage,
    isGroupHint?: boolean
  ): 'sent' | 'delivered' | 'read' | undefined => {
    if (m.direction !== 'out') return undefined;
    let best: 'sent' | 'delivered' | 'read' | undefined =
      m.id > 0 ? pendingAckByMsgIdRef.current.get(m.id) : undefined;
    if (m.wa_msg_id) {
      const isGroup = isGroupHint !== undefined ? isGroupHint : isContactGroup(m.contact_id);
      if (m.channel_id > 0 && m.contact_id > 0) {
        const scoped = pendingAckByScopedWaRef.current.get(
          `ch:${m.channel_id}:ct:${m.contact_id}:${m.wa_msg_id}`
        );
        if (scoped) best = mergeAckStatus(best, scoped) as 'sent' | 'delivered' | 'read';
      }
      if (isGroup && m.contact_id > 0) {
        const groupScoped = pendingAckByScopedWaRef.current.get(
          `ct:${m.contact_id}:group:${m.wa_msg_id}`
        );
        if (groupScoped) best = mergeAckStatus(best, groupScoped) as 'sent' | 'delivered' | 'read';
      }
    }
    return best;
  };
  const mergeTimelineMessage = (
    prev: TimelineMessage,
    next: TimelineMessage
  ): TimelineMessage => {
    if (prev.direction === 'out' && next.direction === 'in') {
      return next.is_revoked && !prev.is_revoked ? { ...prev, is_revoked: true } : prev;
    }
    const sameChannel = next.channel_id === prev.channel_id;
    const upgradedFromInbound = prev.direction === 'in' && next.direction === 'out';
    return {
      ...prev,
      ...next,
      is_revoked: Boolean(prev.is_revoked || next.is_revoked),
      channel_name: next.channel_name || (sameChannel ? prev.channel_name : ''),
      channel_type: next.channel_type || (sameChannel ? prev.channel_type : ''),
      share_mode: next.share_mode || (sameChannel ? prev.share_mode : 'shared_main'),
      sender_name: next.sender_name || prev.sender_name,
      participant_name: next.participant_name || (upgradedFromInbound ? prev.participant_name : ''),
      sender_phone: next.sender_phone || (upgradedFromInbound ? prev.sender_phone : ''),
      sender_jid: next.sender_jid || (upgradedFromInbound ? prev.sender_jid : ''),
      translated_text: next.translated_text || prev.translated_text,
      media_url: next.media_url || prev.media_url,
      reactions: next.reactions ?? prev.reactions,
      ack_status: upgradedFromInbound
        ? next.ack_status || 'sent'
        : mergeAckStatus(prev.ack_status, next.ack_status),
    };
  };
  const mergeStaleTimelineWithLiveMessages = (
    serverMsgs: TimelineMessage[],
    livePrevMsgs: TimelineMessage[],
    targetContactId: number,
    applyAck: (m: TimelineMessage) => TimelineMessage,
    inFlightLiveMutatedIds: Set<number>
  ): TimelineMessage[] => {
    const liveForContact = livePrevMsgs.filter((m) => m.contact_id === targetContactId);
    if (liveForContact.length === 0) {
      return serverMsgs;
    }
    const liveById = new Map<number, TimelineMessage>();
    for (const lm of liveForContact) {
      if (lm.id > 0) {
        liveById.set(lm.id, lm);
      }
    }
    const seenIds = new Set<number>();
    const merged: TimelineMessage[] = serverMsgs.map((sm) => {
      if (sm.id > 0) {
        seenIds.add(sm.id);
        const lm = liveById.get(sm.id);
        if (lm) {
          if (inFlightLiveMutatedIds.has(sm.id)) {
            return applyAck(mergeTimelineMessage(sm, lm));
          }
          if (
            sm.direction === 'out' &&
            lm.direction === 'out' &&
            sm.ack_status !== 'blocked' &&
            lm.ack_status !== 'blocked' &&
            ackRank(lm.ack_status) > ackRank(sm.ack_status)
          ) {
            return applyAck({ ...sm, ack_status: lm.ack_status });
          }
        }
      }
      return sm;
    });
    for (const lm of liveForContact) {
      if (lm.id > 0 && !seenIds.has(lm.id)) {
        if (!inFlightLiveMutatedIds.has(lm.id)) {
          continue;
        }
        seenIds.add(lm.id);
        merged.push(applyAck(lm));
      }
    }
    merged.sort((a, b) => {
      const dt = parseTimeMs(a.sent_at) - parseTimeMs(b.sent_at);
      if (dt !== 0) return dt;
      return a.id - b.id;
    });
    return merged;
  };

  const formatShortLocalTime = (rawTime?: string) => {
    const dt = rawTime ? new Date(rawTime) : new Date();
    if (Number.isNaN(dt.getTime())) return '';
    const now = new Date();
    const pad = (n: number) => String(n).padStart(2, '0');
    if (
      dt.getFullYear() === now.getFullYear() &&
      dt.getMonth() === now.getMonth() &&
      dt.getDate() === now.getDate()
    ) {
      return `${pad(dt.getHours())}:${pad(dt.getMinutes())}`;
    }
    return `${pad(dt.getMonth() + 1)}/${pad(dt.getDate())} ${pad(dt.getHours())}:${pad(dt.getMinutes())}`;
  };

  const bumpContactInList = (
    contactId: number,
    updater: (prev: ContactItem) => ContactItem,
    reorderToTop = true
  ) => {
    setContacts((prev) => {
      const idx = prev.findIndex((c) => c.id === contactId);
      if (idx === -1) return prev;
      const updated = updater(prev[idx]);
      if (!reorderToTop) {
        const next = prev.slice();
        next[idx] = updated;
        return next;
      }
      const rest = prev.filter((c) => c.id !== contactId);
      if (updated.is_pinned) {
        return [updated, ...rest];
      }
      const firstUnpinned = rest.findIndex((c) => !c.is_pinned);
      if (firstUnpinned === -1) {
        return [...rest, updated];
      }
      return [...rest.slice(0, firstUnpinned), updated, ...rest.slice(firstUnpinned)];
    });
  };

  loadContactsRef.current = loadContacts;
  loadTimelineRef.current = loadTimeline;

  useEffect(() => {
    loadContacts();
    if (selectedId) {
      loadTimeline(selectedId, false);
    }
  }, [inboxSyncTick, enableSandboxSim]);

  useEffect(() => {
    return subscribeWSEvents((frame) => {
      const p = frame.payload || {};
      if (frame.type === 'message.new') {
        const incoming = p.message as TimelineMessage | undefined;
        const cid = Number(p.contact_id || incoming?.contact_id || 0);
        if (!cid) return;

        if (incoming && incoming.id) {
          const isGroupHint = typeof p.is_group === 'boolean' ? Boolean(p.is_group) : undefined;
          const cachedAck = getCachedOutboundAck(incoming, isGroupHint);
          const normalizedMsg: TimelineMessage = {
            ...incoming,
            ack_status:
              incoming.direction === 'out'
                ? mergeAckStatus(incoming.ack_status, cachedAck)
                : incoming.ack_status,
            channel_name: incoming.channel_name || p.channel_name || '',
            channel_type: incoming.channel_type || p.channel_type || '',
            share_mode: incoming.share_mode || p.share_mode || 'shared_main',
            sender_name: incoming.sender_name || p.sender_name || '',
            participant_name: incoming.participant_name || '',
            sender_phone: incoming.sender_phone || '',
            sender_jid: incoming.sender_jid || '',
          };

          const msgId = normalizedMsg.id || 0;
          const isInbound = normalizedMsg.direction === 'in';
          const isMobileOutbound =
            normalizedMsg.direction === 'out' && normalizedMsg.source === 'mobile_app';
          const isOutWorkbench =
            normalizedMsg.direction === 'out' &&
            !isMobileOutbound &&
            normalizedMsg.source !== 'ai';
          const seenEntry =
            msgId > 0 ? seenRealtimeMsgStateRef.current.get(msgId) : undefined;
          const isSelected = selectedIdRef.current === cid;
          const isActivelyReadOpen = isSelected && autoSelectedContactIdRef.current !== cid;
          const existingTimelineMsg =
            isSelected && activeContactRef.current?.id === cid
              ? messagesRef.current.find((m) => m.id === msgId)
              : undefined;
          const knownOutboundForId =
            seenEntry?.direction === 'out' || existingTimelineMsg?.direction === 'out';

          // Skip stale inbound frames for already-corrected/outbound or already-seen same-ID messages
          // BEFORE mutating open timeline, issuing POST /read, updating channel windows, or regressing contact summary.
          if (isInbound && (knownOutboundForId || Boolean(seenEntry))) {
            return;
          }

          const isCorrectionFrame =
            isMobileOutbound &&
            (Boolean(p.reclassified_from_inbound) ||
              typeof p.unread_delta === 'number' ||
              (Boolean(seenEntry) && seenEntry!.inboundState !== 'none'));
          // Skip duplicate mobile_app outbound replays for an ID whose correction/outbound was already applied,
          // only upgrading an open timeline row if it somehow still displays as 'in'.
          const isDuplicateMobileOutboundReplay =
            isMobileOutbound &&
            (Boolean(seenEntry?.correctionApplied) ||
              (seenEntry?.direction === 'out' && !isCorrectionFrame));
          if (isDuplicateMobileOutboundReplay) {
            if (
              isSelected &&
              activeContactRef.current?.id === cid &&
              existingTimelineMsg &&
              existingTimelineMsg.direction === 'in'
            ) {
              markTimelineReqMutated(cid, false, normalizedMsg.id);
              setMessages((prev) =>
                prev.map((m) =>
                  m.id === normalizedMsg.id && m.direction === 'in'
                    ? mergeTimelineMessage(m, normalizedMsg)
                    : m
                )
              );
            }
            return;
          }

          const hasInFlightOptimistic =
            normalizedMsg.direction === 'out' &&
            normalizedMsg.source === 'workbench' &&
            optimisticOutboundsRef.current.some(
              (it) =>
                it.status === 'sending' &&
                it.contactId === cid &&
                it.channelId === normalizedMsg.channel_id
            );

          const eventEpoch = ++syncEpochRef.current;
          const cachedMsg = (recentConfirmedMsgsRef.current.get(cid) || []).find(
            (entry) => entry.item.id === normalizedMsg.id
          )?.item;
          const mergedMsg = existingTimelineMsg
            ? mergeTimelineMessage(existingTimelineMsg, normalizedMsg)
            : cachedMsg
            ? mergeTimelineMessage(cachedMsg, normalizedMsg)
            : normalizedMsg;

          if (!hasInFlightOptimistic) {
            markTimelineReqMutated(cid, false, mergedMsg.id);
            recordRecentConfirmed(
              recentConfirmedMsgsRef.current,
              cid,
              mergedMsg,
              eventEpoch,
              false,
              markTimelineReqCacheEvicted
            );
          }

          if (
            isSelected &&
            activeContactRef.current?.id === cid &&
            !hasInFlightOptimistic
          ) {
            setMessages((prev) =>
              prev.some((m) => m.id === mergedMsg.id)
                ? prev.map((m) => (m.id === mergedMsg.id ? mergeTimelineMessage(m, mergedMsg) : m))
                : [...prev, mergedMsg]
            );
          }

          if (normalizedMsg.direction === 'in' && isSelected) {
            if (isActivelyReadOpen) {
              void apiFetch(`/api/v1/contacts/${cid}/read`, { method: 'POST' }).catch(() => {});
            }
            const nowMs = Date.now();
            setChannelWindows((prev) =>
              prev.map((w) => {
                if (w.channel_id !== normalizedMsg.channel_id) return w;
                const isWaba =
                  w.channel_type === 'waba_api' ||
                  normalizedMsg.channel_type === 'waba_api' ||
                  Boolean(w.requires_24h_window);
                return isWaba
                  ? computeNextWabaWindow(w, normalizedMsg.sent_at, nowMs)
                  : {
                      ...w,
                      can_reach: true,
                      unreachable_reason: '',
                      has_history: true,
                      has_inbound: true,
                    };
              })
            );
          }

          const known = contactsRef.current.some((c) => c.id === cid);
          const prevInboundState = seenEntry?.inboundState || 'none';
          const prevInboundEpoch = seenEntry?.inboundEpoch || 0;
          if (!known) {
            if (normalizedMsg.id) {
              if (isInbound) {
                lastInboundEventEpochRef.current.set(cid, eventEpoch);
                lastUnreadMutationEpochRef.current.set(cid, eventEpoch);
                setBoundedSeenRealtimeMsg(seenRealtimeMsgStateRef.current, normalizedMsg.id, {
                  contactId: cid,
                  direction: 'in',
                  inboundState: isActivelyReadOpen ? 'read' : 'unread',
                  inboundEpoch: isActivelyReadOpen ? 0 : eventEpoch,
                  outboundSeenEpoch: 0,
                  correctionApplied: false,
                });
              } else if (normalizedMsg.direction === 'out') {
                setBoundedSeenRealtimeMsg(seenRealtimeMsgStateRef.current, normalizedMsg.id, {
                  contactId: cid,
                  direction: 'out',
                  inboundState: prevInboundState,
                  inboundEpoch: prevInboundEpoch,
                  outboundSeenEpoch: eventEpoch,
                  correctionApplied: isCorrectionFrame,
                });
              }
            }
            void loadContactsRef.current();
          } else {
            const preview = String(p.last_msg_preview || normalizedMsg.content || '');
            const lastAt = String(p.last_msg_at || formatShortLocalTime(normalizedMsg.sent_at));
            const shareMode = (normalizedMsg.share_mode || p.share_mode || '') as ContactItem['last_channel_mode'];
            const chType = (normalizedMsg.channel_type || p.channel_type || '') as ContactItem['last_channel_type'];
            const hasAIFlag = typeof p.ai_takeover === 'boolean';
            const prevContact = contactsRef.current.find((c) => c.id === cid);
            const aiChanged = hasAIFlag && prevContact && Boolean(prevContact.ai_takeover) !== Boolean(p.ai_takeover);

            const msgTsMs = parseTimeMs(normalizedMsg.sent_at);
            const payloadSummaryTsMs = parseTimeMs(p.last_msg_sent_at);
            const cachedMeta = latestContactMsgMetaRef.current.get(cid);
            const contactSummaryTsMs = parseTimeMs(prevContact?.last_msg_sent_at);
            const knownTsMs = Math.max(cachedMeta?.tsMs || 0, contactSummaryTsMs);
            const knownMsgId =
              cachedMeta && cachedMeta.tsMs >= contactSummaryTsMs ? cachedMeta.msgId : 0;

            const payloadSaysStale =
              payloadSummaryTsMs > 0 && msgTsMs > 0 && msgTsMs < payloadSummaryTsMs;
            const isOlderThanKnown = isServerMsgOlder(msgTsMs, msgId, knownTsMs, knownMsgId);
            const shouldAdvanceSummary = !payloadSaysStale && !isOlderThanKnown;

            if (shouldAdvanceSummary) {
              const prevSummary = recentContactSummaryRef.current.get(cid);
              optimisticSummaryBackupRef.current.delete(cid);
              if (msgTsMs > 0 || msgId > 0) {
                latestContactMsgMetaRef.current.set(cid, {
                  tsMs: msgTsMs || knownTsMs,
                  msgId,
                });
              }
              recentContactSummaryRef.current.set(cid, {
                tsMs: msgTsMs || knownTsMs,
                msgId,
                eventEpoch,
                last_msg_preview: preview,
                last_msg_direction: normalizedMsg.direction,
                last_msg_at: lastAt || prevContact?.last_msg_at,
                last_msg_sent_at: normalizedMsg.sent_at || prevContact?.last_msg_sent_at,
                unreplied_minutes: 0,
                last_channel_mode: shareMode || prevContact?.last_channel_mode,
                last_channel_type: chType || prevContact?.last_channel_type,
                isGroup: Boolean(prevContact?.is_group || prevSummary?.isGroup || p.is_group),
                qualStatus: p.qual_status
                  ? normalizeQual(String(p.qual_status))
                  : prevContact?.qual_status || prevSummary?.qualStatus,
                aiTakeover: hasAIFlag
                  ? Boolean(p.ai_takeover)
                  : prevSummary?.aiTakeover !== undefined
                  ? prevSummary.aiTakeover
                  : prevContact?.ai_takeover,
                hasSharedMain: Boolean(
                  prevContact?.has_shared_main ||
                    prevSummary?.hasSharedMain ||
                    shareMode === 'shared_main'
                ),
                hasPrivateChannel: Boolean(
                  prevContact?.has_private_channel ||
                    prevSummary?.hasPrivateChannel ||
                    shareMode === 'bound_private'
                ),
                hasWabaApi: Boolean(
                  prevContact?.has_waba_api ||
                    prevSummary?.hasWabaApi ||
                    chType === 'waba_api'
                ),
              });
            } else {
              const existingSummary = recentContactSummaryRef.current.get(cid);
              if (existingSummary) {
                recentContactSummaryRef.current.set(cid, {
                  ...existingSummary,
                  eventEpoch,
                  aiTakeover: hasAIFlag ? Boolean(p.ai_takeover) : existingSummary.aiTakeover,
                  hasSharedMain: Boolean(existingSummary.hasSharedMain || shareMode === 'shared_main'),
                  hasPrivateChannel: Boolean(
                    existingSummary.hasPrivateChannel || shareMode === 'bound_private'
                  ),
                  hasWabaApi: Boolean(existingSummary.hasWabaApi || chType === 'waba_api'),
                });
              }
            }

            const lastReadEpoch = lastContactReadEpochRef.current.get(cid) || 0;
            const prevInboundAlreadyCleared =
              prevInboundState === 'read' ||
              (prevInboundState === 'unread' && prevInboundEpoch <= lastReadEpoch);
            let unreadAction: 'none' | 'clear' | 'inc' | 'dec' = 'none';

            if (isActivelyReadOpen) {
              unreadAction = 'clear';
              lastContactReadEpochRef.current.set(cid, eventEpoch);
              lastUnreadMutationEpochRef.current.set(cid, eventEpoch);
              if (msgId > 0) {
                if (isInbound && !seenEntry) {
                  setBoundedSeenRealtimeMsg(seenRealtimeMsgStateRef.current, msgId, {
                    contactId: cid,
                    direction: 'in',
                    inboundState: 'read',
                    inboundEpoch: 0,
                    outboundSeenEpoch: 0,
                    correctionApplied: false,
                  });
                } else if (isCorrectionFrame) {
                  setBoundedSeenRealtimeMsg(seenRealtimeMsgStateRef.current, msgId, {
                    contactId: cid,
                    direction: 'out',
                    inboundState: prevInboundState,
                    inboundEpoch: prevInboundEpoch,
                    outboundSeenEpoch: eventEpoch,
                    correctionApplied: true,
                  });
                } else if (normalizedMsg.direction === 'out' && !seenEntry?.correctionApplied) {
                  setBoundedSeenRealtimeMsg(seenRealtimeMsgStateRef.current, msgId, {
                    contactId: cid,
                    direction: 'out',
                    inboundState: prevInboundState,
                    inboundEpoch: prevInboundEpoch,
                    outboundSeenEpoch: eventEpoch,
                    correctionApplied: false,
                  });
                }
              }
            } else if (isInbound) {
              if (msgId > 0 && seenEntry) {
                unreadAction = 'none';
              } else {
                unreadAction = 'inc';
                lastInboundEventEpochRef.current.set(cid, eventEpoch);
                lastUnreadMutationEpochRef.current.set(cid, eventEpoch);
                if (msgId > 0) {
                  setBoundedSeenRealtimeMsg(seenRealtimeMsgStateRef.current, msgId, {
                    contactId: cid,
                    direction: 'in',
                    inboundState: 'unread',
                    inboundEpoch: eventEpoch,
                    outboundSeenEpoch: 0,
                    correctionApplied: false,
                  });
                }
              }
            } else if (isCorrectionFrame) {
              const shouldDecrement =
                typeof p.unread_delta === 'number'
                  ? p.unread_delta < 0 && !prevInboundAlreadyCleared
                  : !prevInboundAlreadyCleared;
              if (shouldDecrement) {
                unreadAction = 'dec';
                lastUnreadMutationEpochRef.current.set(cid, eventEpoch);
              }
              if (msgId > 0) {
                setBoundedSeenRealtimeMsg(seenRealtimeMsgStateRef.current, msgId, {
                  contactId: cid,
                  direction: 'out',
                  inboundState: prevInboundState,
                  inboundEpoch: prevInboundEpoch,
                  outboundSeenEpoch: eventEpoch,
                  correctionApplied: true,
                });
              }
            } else {
              if (isOutWorkbench && shouldAdvanceSummary) {
                unreadAction = 'clear';
                lastContactReadEpochRef.current.set(cid, eventEpoch);
                lastUnreadMutationEpochRef.current.set(cid, eventEpoch);
              }
              if (normalizedMsg.direction === 'out' && msgId > 0 && !seenEntry?.correctionApplied) {
                setBoundedSeenRealtimeMsg(seenRealtimeMsgStateRef.current, msgId, {
                  contactId: cid,
                  direction: 'out',
                  inboundState: prevInboundState,
                  inboundEpoch: prevInboundEpoch,
                  outboundSeenEpoch: eventEpoch,
                  correctionApplied: false,
                });
              }
            }

            if (
              (unreadAction === 'dec' && prevInboundState === 'none') ||
              (unreadAction !== 'none' && contactsUnreadReconcileTimerRef.current !== null)
            ) {
              scheduleContactsUnreadReconcile();
            }

            if (hasAIFlag || shareMode === 'shared_main' || shareMode === 'bound_private' || chType === 'waba_api') {
              setActiveContact((prev) =>
                prev && prev.id === cid
                  ? {
                      ...prev,
                      ai_takeover: hasAIFlag ? Boolean(p.ai_takeover) : prev.ai_takeover,
                      has_shared_main: prev.has_shared_main || shareMode === 'shared_main',
                      has_private_channel: prev.has_private_channel || shareMode === 'bound_private',
                      has_waba_api: prev.has_waba_api || chType === 'waba_api',
                    }
                  : prev
              );
              if (isSelected && activeContactRef.current?.id === cid) {
                if (shareMode === 'shared_main') setHasSharedMain(true);
                if (shareMode === 'bound_private') setHasPrivateChannel(true);
                if (chType === 'waba_api') setHasWabaApi(true);
              }
            }
            if (aiChanged) {
              void loadInboxTree();
            }

            bumpContactInList(
              cid,
              (c) => ({
                ...c,
                is_group: Boolean(c.is_group || p.is_group),
                qual_status: p.qual_status ? normalizeQual(String(p.qual_status)) : c.qual_status,
                ai_takeover: hasAIFlag ? Boolean(p.ai_takeover) : c.ai_takeover,
                unread_count:
                  unreadAction === 'clear'
                    ? 0
                    : unreadAction === 'inc'
                    ? (c.unread_count || 0) + 1
                    : unreadAction === 'dec'
                    ? Math.max(0, (c.unread_count || 0) - 1)
                    : c.unread_count,
                last_msg_preview: shouldAdvanceSummary ? preview : c.last_msg_preview,
                last_msg_direction: shouldAdvanceSummary
                  ? normalizedMsg.direction
                  : c.last_msg_direction,
                last_msg_at: shouldAdvanceSummary ? lastAt || c.last_msg_at : c.last_msg_at,
                last_msg_sent_at:
                  shouldAdvanceSummary && normalizedMsg.sent_at
                    ? normalizedMsg.sent_at
                    : c.last_msg_sent_at,
                unreplied_minutes: shouldAdvanceSummary ? 0 : c.unreplied_minutes,
                last_channel_mode: shouldAdvanceSummary
                  ? shareMode || c.last_channel_mode
                  : c.last_channel_mode,
                last_channel_type: shouldAdvanceSummary
                  ? chType || c.last_channel_type
                  : c.last_channel_type,
                has_shared_main: c.has_shared_main || shareMode === 'shared_main',
                has_private_channel: c.has_private_channel || shareMode === 'bound_private',
                has_waba_api: c.has_waba_api || chType === 'waba_api',
              }),
              shouldAdvanceSummary
            );
          }
        } else {
          void loadContactsRef.current();
          if (selectedIdRef.current === cid) {
            void loadTimelineRef.current(cid, false);
          }
        }
        return;
      }

      if (frame.type === 'message.ack') {
        const waIds: string[] = (Array.isArray(p.wa_msg_ids) ? p.wa_msg_ids : [])
          .map((id: any) => String(id || '').trim())
          .filter((id: string) => Boolean(id));
        const msgIds: number[] = Array.isArray(p.message_ids)
          ? p.message_ids.map((id: any) => Number(id)).filter((id: number) => id > 0)
          : [];
        const channelId = Number(p.channel_id || 0);
        const rawContactIds: number[] = Array.isArray(p.contact_ids)
          ? p.contact_ids.map((id: any) => Number(id)).filter((id: number) => id > 0)
          : [];
        if (Number(p.contact_id || 0) > 0) {
          rawContactIds.push(Number(p.contact_id));
        }
        const contactIds = Array.from(new Set(rawContactIds));
        const ackStatus = String(p.ack_status || '') as 'sent' | 'delivered' | 'read';
        if (ackRank(ackStatus) === 0) return;

        const hasMsgIds = msgIds.length > 0;
        const waIdSet = new Set(waIds);
        const msgIdSet = new Set(msgIds);
        let matchesLegacyWa: ((m: TimelineMessage, isGroup: boolean) => boolean) | null = null;

        let ackCacheOverflowed = false;
        if (hasMsgIds) {
          for (const mid of msgIds) {
            if (setBoundedPendingAck(pendingAckByMsgIdRef.current, mid, ackStatus)) {
              ackCacheOverflowed = true;
            }
          }
        } else if (waIds.length > 0) {
          if (channelId > 0 && contactIds.length === 1) {
            const targetCid = contactIds[0];
            for (const wid of waIds) {
              if (
                setBoundedPendingAck(
                  pendingAckByScopedWaRef.current,
                  `ch:${channelId}:ct:${targetCid}:${wid}`,
                  ackStatus
                )
              ) {
                ackCacheOverflowed = true;
              }
            }
            matchesLegacyWa = (m) =>
              Boolean(m.wa_msg_id) &&
              waIdSet.has(m.wa_msg_id) &&
              m.channel_id === channelId &&
              m.contact_id === targetCid;
          } else if (
            channelId === 0 &&
            contactIds.length === 1 &&
            p.is_group !== false &&
            isContactGroup(contactIds[0])
          ) {
            const targetCid = contactIds[0];
            for (const wid of waIds) {
              if (
                setBoundedPendingAck(
                  pendingAckByScopedWaRef.current,
                  `ct:${targetCid}:group:${wid}`,
                  ackStatus
                )
              ) {
                ackCacheOverflowed = true;
              }
            }
            matchesLegacyWa = (m, isGroup) =>
              isGroup &&
              Boolean(m.wa_msg_id) &&
              waIdSet.has(m.wa_msg_id) &&
              m.contact_id === targetCid;
          } else {
            // Ambiguous legacy ACK (e.g. channel_id + wa_msg_ids without contact/message_ids):
            // never guess DM vs group or pollute pending ACK cache; trigger one bounded sync if open chat has a match.
            const curCid = selectedIdRef.current;
            const activeCt = activeContactRef.current;
            if (
              curCid &&
              activeCt?.id === curCid &&
              (contactIds.length === 0 || contactIds.includes(curCid)) &&
              (typeof p.is_group !== 'boolean' || Boolean(activeCt.is_group) === p.is_group)
            ) {
              const cachedForCur = (recentConfirmedMsgsRef.current.get(curCid) || []).map(
                (entry) => entry.item
              );
              const hasCandidate = [...messagesRef.current, ...cachedForCur].some(
                (m) =>
                  m.contact_id === curCid &&
                  m.direction === 'out' &&
                  Boolean(m.wa_msg_id) &&
                  waIdSet.has(m.wa_msg_id) &&
                  (channelId === 0 || m.channel_id === channelId) &&
                  ackRank(ackStatus) > ackRank(m.ack_status)
              );
              if (hasCandidate) {
                scheduleBoundedLegacyAckSync(curCid);
              }
            }
            return;
          }
        } else {
          return;
        }
        if (ackCacheOverflowed && activeTimelineReqRef.current) {
          markTimelineReqMutated(activeTimelineReqRef.current.contactId, true);
        }

        const ackMatchesMessage = (m: TimelineMessage, isGroup: boolean): boolean => {
          if (m.direction !== 'out') return false;
          if (hasMsgIds) {
            return m.id > 0 && msgIdSet.has(m.id);
          }
          return Boolean(matchesLegacyWa && matchesLegacyWa(m, isGroup));
        };

        const ackEpoch = ++syncEpochRef.current;
        for (const [cidKey, entries] of recentConfirmedMsgsRef.current.entries()) {
          const cidIsGroup = isContactGroup(cidKey);
          let cacheChanged = false;
          const nextEntries = entries.map((entry) => {
            const m = entry.item;
            if (ackMatchesMessage(m, cidIsGroup)) {
              const merged = mergeAckStatus(m.ack_status, ackStatus);
              if (merged !== m.ack_status) {
                cacheChanged = true;
                return {
                  ...entry,
                  confirmedEpoch: ackEpoch,
                  confirmedAtMs: Date.now(),
                  item: { ...m, ack_status: merged },
                };
              }
            }
            return entry;
          });
          if (cacheChanged) {
            recentConfirmedMsgsRef.current.set(cidKey, nextEntries);
          }
        }

        setMessages((prev) => {
          let changed = false;
          const next = prev.map((m) => {
            if (ackMatchesMessage(m, isContactGroup(m.contact_id))) {
              const merged = mergeAckStatus(m.ack_status, ackStatus);
              if (merged !== m.ack_status) {
                changed = true;
                return { ...m, ack_status: merged };
              }
            }
            return m;
          });
          return changed ? next : prev;
        });
        return;
      }

      const patchMessageFieldAndTrack = (
        msgId: number,
        cid: number,
        patch: Partial<TimelineMessage>
      ) => {
        const evEpoch = ++syncEpochRef.current;
        const nowMs = Date.now();
        let updatedInCache = false;
        let matchedCacheCid = 0;
        for (const [cidKey, entries] of recentConfirmedMsgsRef.current.entries()) {
          if (entries.some((entry) => entry.item.id === msgId)) {
            updatedInCache = true;
            matchedCacheCid = cidKey;
            recentConfirmedMsgsRef.current.set(
              cidKey,
              entries.map((entry) =>
                entry.item.id === msgId
                  ? {
                      ...entry,
                      confirmedEpoch: evEpoch,
                      confirmedAtMs: nowMs,
                      item: { ...entry.item, ...patch },
                    }
                  : entry
              )
            );
          }
        }
        const targetCid = cid || matchedCacheCid || activeTimelineReqRef.current?.contactId || 0;
        if (
          activeTimelineReqRef.current ||
          (targetCid > 0 && timelineReconcilePendingContactIdRef.current === targetCid)
        ) {
          markTimelineReqMutated(targetCid, !updatedInCache, msgId);
        }
        setMessages((prev) =>
          prev.some((m) => m.id === msgId)
            ? prev.map((m) => (m.id === msgId ? { ...m, ...patch } : m))
            : prev
        );
      };

      if (frame.type === 'message.translated') {
        const msgId = Number(p.message_id || 0);
        const cid = Number(p.contact_id || 0);
        const translated = String(p.translated_text || '');
        if (!msgId || !translated) return;
        patchMessageFieldAndTrack(msgId, cid, { translated_text: translated });
        return;
      }

      if (frame.type === 'message.media_ready') {
        const msgId = Number(p.message_id || 0);
        const cid = Number(p.contact_id || 0);
        const mediaUrl = String(p.media_url || '');
        if (!msgId || !mediaUrl) return;
        patchMessageFieldAndTrack(msgId, cid, { media_url: mediaUrl });
        return;
      }

      if (frame.type === 'message.reaction') {
        const msgId = Number(p.message_id || 0);
        const cid = Number(p.contact_id || 0);
        const reactions: MessageReactionItem[] = Array.isArray(p.reactions) ? p.reactions : [];
        if (!msgId) return;
        patchMessageFieldAndTrack(msgId, cid, { reactions });
        return;
      }

      if (frame.type === 'contact.avatar') {
        const cid = Number(p.contact_id || 0);
        if (!cid) return;
        const avatarUrl = String(p.avatar_url || '');
        setContacts((prev) =>
          prev.some((c) => c.id === cid)
            ? prev.map((c) => (c.id === cid ? { ...c, avatar_url: avatarUrl } : c))
            : prev
        );
        setActiveContact((prev) => (prev && prev.id === cid ? { ...prev, avatar_url: avatarUrl } : prev));
        return;
      }

      if (frame.type === 'contact.read') {
        const cid = Number(p.contact_id || 0);
        if (!cid) return;
        if (autoSelectedContactIdRef.current === cid) {
          autoSelectedContactIdRef.current = null;
        }
        const readEpoch = ++syncEpochRef.current;
        lastContactReadEpochRef.current.set(cid, readEpoch);
        lastUnreadMutationEpochRef.current.set(cid, readEpoch);
        setContacts((prev) =>
          prev.some((c) => c.id === cid && (c.unread_count || 0) > 0)
            ? prev.map((c) => (c.id === cid ? { ...c, unread_count: 0 } : c))
            : prev
        );
        return;
      }

      if (frame.type === 'contact.updated') {
        const cid = Number(p.contact_id || 0);
        if (!cid || typeof p.ai_takeover !== 'boolean') return;
        const nextAI = Boolean(p.ai_takeover);
        setContacts((prev) =>
          prev.some((c) => c.id === cid)
            ? prev.map((c) => (c.id === cid ? { ...c, ai_takeover: nextAI } : c))
            : prev
        );
        setActiveContact((prev) => (prev && prev.id === cid ? { ...prev, ai_takeover: nextAI } : prev));
        void loadInboxTree();
        return;
      }

      if (frame.type === 'history.synced') {
        if (historyRefreshTimerRef.current !== null) {
          window.clearTimeout(historyRefreshTimerRef.current);
        }
        historyRefreshTimerRef.current = window.setTimeout(() => {
          historyRefreshTimerRef.current = null;
          if (!isMountedRef.current) return;
          void loadContactsRef.current();
          void loadInboxTree();
        }, 350);

        const syncedIds: number[] = Array.isArray(p.contact_ids)
          ? p.contact_ids.map((x: any) => Number(x)).filter((x: number) => x > 0)
          : [];
        const curId = selectedIdRef.current;
        if (curId && (syncedIds.length === 0 || syncedIds.includes(curId))) {
          const scrollEl = timelineScrollRef.current;
          if (scrollEl && renderedContactIdRef.current === curId) {
            pendingPrependAnchorRef.current = {
              contactId: curId,
              prevScrollHeight: scrollEl.scrollHeight,
              prevScrollTop: scrollEl.scrollTop,
            };
          }
          void loadTimelineRef.current(curId, false);
        }
        return;
      }

      if (frame.type === 'contact.followup') {
        const fu = p.follow_up as ContactFollowUp | undefined;
        const cid = Number(p.contact_id || fu?.contact_id || 0);
        if (!cid || !fu) return;
        const hasInFlightWhisper = optimisticWhispersRef.current.some(
          (it) => it.status === 'sending' && it.contactId === cid && it.entryType === fu.entry_type
        );
        if (
          selectedIdRef.current === cid &&
          activeContactRef.current?.id === cid &&
          !hasInFlightWhisper
        ) {
          setFollowUps((prev) =>
            prev.some((item) => item.id === fu.id)
              ? prev
              : [fu, ...prev].slice(0, MAX_FOLLOWUPS_LIMIT)
          );
        }
        if (fu.entry_type === 'whisper') {
          const wPrev = fu.content.trim().length > 60 ? `${fu.content.trim().slice(0, 60)}...` : fu.content.trim();
          bumpContactInList(
            cid,
            (c) => ({
              ...c,
              last_whisper_id: fu.id,
              last_whisper_author_id: fu.author_user_id,
              last_whisper_author: fu.author_name,
              last_whisper_preview: wPrev,
              last_whisper_at: formatShortLocalTime(fu.created_at),
            }),
            false
          );
        }
      }
    });
  }, []);

  useEffect(() => {
    if (inboxFocusContactId) {
      autoSelectedContactIdRef.current = null;
      setUnreadScopeRetainedId(null);
      setSearch('');
      setOwnerFilter('all');
      setChatTypeFilter('all');
      setQuickScope('all');
      setStageFilterKey(null);
      setFilterUnlinkedOnly(false);
      setFilterSharedMainOnly(false);
      setFilterTimeoutOnly(false);
      setActiveCustomViewId(null);
      clearLocalContactUnread(inboxFocusContactId);
      if (selectedIdRef.current === inboxFocusContactId) {
        void markContactReadRemote(inboxFocusContactId);
      }
      setSelectedId(inboxFocusContactId);
      clearInboxFocusContact();
    }
  }, [inboxFocusContactId, clearInboxFocusContact, clearLocalContactUnread, markContactReadRemote]);

  useEffect(() => {
    ++timelineReqSeqRef.current;
    activeTimelineReqRef.current = null;
    clearTimelineReconcileState();
    invalidatePreviewTranslation();
    setQuotedMsg(null);
    setComposerEmojiOpen(false);
    setReactionPickerMsgId(null);
    setHistorySyncMeta(null);
    setPendingColdSend(null);
    clearStagedFile();
    if (selectedId) {
      loadTimeline(selectedId, true);
    }
  }, [selectedId]);

  // Auto-clear unread whisper badge after the user stays on the visible active conversation
  useEffect(() => {
    if (!selectedId) return;
    const ct = contacts.find((c) => c.id === selectedId);
    const maxFromFollowUps = followUps.reduce(
      (max, fu) =>
        fu.contact_id === selectedId && fu.entry_type === 'whisper' && fu.id > max ? fu.id : max,
      0
    );
    const maxWhisperId = Math.max(ct?.last_whisper_id || 0, maxFromFollowUps);
    if (maxWhisperId <= 0 || (whisperReadMap[selectedId] || 0) >= maxWhisperId) {
      return;
    }

    let timer: number | null = null;
    const scheduleClear = () => {
      if (timer !== null) window.clearTimeout(timer);
      timer = window.setTimeout(() => {
        markWhisperRead(selectedId, maxWhisperId);
      }, 1800);
    };

    const onVisibilityChange = () => {
      if (document.visibilityState === 'visible') {
        scheduleClear();
      } else if (timer !== null) {
        window.clearTimeout(timer);
        timer = null;
      }
    };

    if (document.visibilityState === 'visible') {
      scheduleClear();
    }
    document.addEventListener('visibilitychange', onVisibilityChange);
    return () => {
      if (timer !== null) window.clearTimeout(timer);
      document.removeEventListener('visibilitychange', onVisibilityChange);
    };
  }, [selectedId, contacts, followUps, whisperReadMap, markWhisperRead]);

  const compass = useMemo(
    () => computeSolarCompass(activeContact?.timezone || ''),
    [activeContact?.timezone, inboxSyncTick, clockTick]
  );

  const toOptimisticTimelineMessage = (item: OptimisticOutboundItem): TimelineMessage => {
    const trimmedContent = item.contentToSend.trim();
    let displayContent = item.contentToSend;
    if (item.msgType === 'image') {
      displayContent = trimmedContent || '[图片]';
    } else if (item.msgType === 'video' || item.msgType === 'audio' || item.msgType === 'document') {
      const fName = item.file?.name || '附件';
      displayContent = trimmedContent ? `${fName}\n${trimmedContent}` : fName;
    }
    const trimmedNote = item.origNote.trim();
    const translatedText = trimmedNote
      ? trimmedNote.startsWith('中文原稿：')
        ? trimmedNote
        : `中文原稿：${trimmedNote}`
      : '';
    return {
      id: item.tempId,
      conversation_id: 0,
      contact_id: item.contactId,
      channel_id: item.channelId,
      channel_name: item.channelName,
      channel_type: item.channelType,
      share_mode: item.shareMode,
      wa_msg_id: '',
      direction: 'out',
      source: 'workbench',
      sender_user_id: item.senderUserId,
      sender_name: item.senderName,
      msg_type: item.msgType,
      content: displayContent,
      quote_preview: item.quotePreview || undefined,
      media_url: item.localBlobUrl || undefined,
      translated_text: translatedText,
      ack_status: item.status,
      is_revoked: false,
      risk_flag: item.status === 'blocked' ? 'shield_blocked' : '',
      sent_at: item.sentAt,
    };
  };

  const toOptimisticFollowUp = (item: OptimisticWhisperItem): ContactFollowUp => ({
    id: item.tempId,
    contact_id: item.contactId,
    author_user_id: item.authorUserId,
    author_name: item.authorName,
    entry_type: item.entryType,
    content: item.content,
    created_at: item.createdAt,
  });

  // Merge messages, follow-ups, and optimistic outbound items chronologically for the center timeline
  const timelineEntries = useMemo<TimelineEntry[]>(() => {
    const out: TimelineEntry[] = [];
    for (const m of messages) {
      const tsMs = new Date(m.sent_at).getTime();
      out.push({
        kind: 'message',
        tsMs: Number.isNaN(tsMs) ? 0 : tsMs,
        iso: m.sent_at,
        msg: m,
        clientKey: clientKeyByMsgIdRef.current.get(m.id),
      });
    }
    for (const item of optimisticOutbounds) {
      if (item.contactId !== selectedId) continue;
      const tsMs = new Date(item.sentAt).getTime();
      out.push({
        kind: 'message',
        tsMs: Number.isNaN(tsMs) ? 0 : tsMs,
        iso: item.sentAt,
        msg: toOptimisticTimelineMessage(item),
        clientKey: item.clientKey,
        optimistic: item,
      });
    }
    for (const fu of followUps) {
      const tsMs = new Date(fu.created_at).getTime();
      out.push({
        kind: 'followup',
        tsMs: Number.isNaN(tsMs) ? 0 : tsMs,
        iso: fu.created_at,
        fu,
        clientKey: clientKeyByFollowUpIdRef.current.get(fu.id),
      });
    }
    for (const item of optimisticWhispers) {
      if (item.contactId !== selectedId) continue;
      const tsMs = new Date(item.createdAt).getTime();
      out.push({
        kind: 'followup',
        tsMs: Number.isNaN(tsMs) ? 0 : tsMs,
        iso: item.createdAt,
        fu: toOptimisticFollowUp(item),
        clientKey: item.clientKey,
        optimisticWhisper: item,
      });
    }
    out.sort((a, b) => {
      if (a.tsMs !== b.tsMs) return a.tsMs - b.tsMs;
      const aId = a.kind === 'message' ? a.msg.id : a.fu.id;
      const bId = b.kind === 'message' ? b.msg.id : b.fu.id;
      if (aId > 0 && bId > 0) return aId - bId;
      if (aId < 0 && bId < 0) return bId - aId;
      return bId - aId;
    });
    return out;
  }, [messages, followUps, optimisticOutbounds, optimisticWhispers, selectedId]);

  const activeOptimisticWhisperMap = useMemo(() => {
    const map = new Map<number, OptimisticWhisperItem>();
    for (const item of optimisticWhispers) {
      if (item.contactId === selectedId) {
        map.set(item.tempId, item);
      }
    }
    return map;
  }, [optimisticWhispers, selectedId]);

  const mergedFollowUps = useMemo<ContactFollowUp[]>(() => {
    const activeOpts = optimisticWhispers
      .filter((item) => item.contactId === selectedId)
      .sort((a, b) => a.tempId - b.tempId)
      .map(toOptimisticFollowUp);
    return [...activeOpts, ...followUps];
  }, [optimisticWhispers, followUps, selectedId]);

  const followUpCounts = useMemo(() => {
    let manual = 0;
    let whisper = 0;
    let system = 0;
    for (const fu of mergedFollowUps) {
      const et = fu.entry_type || 'manual';
      if (et === 'whisper') whisper++;
      else if (et === 'system') system++;
      else manual++;
    }
    return {
      all: mergedFollowUps.length,
      manual,
      whisper,
      system,
    };
  }, [mergedFollowUps]);

  const filteredFollowUps = useMemo<ContactFollowUp[]>(() => {
    if (followUpFilter === 'all') return mergedFollowUps;
    return mergedFollowUps.filter((fu) => (fu.entry_type || 'manual') === followUpFilter);
  }, [mergedFollowUps, followUpFilter]);

  useLayoutEffect(() => {
    if (!activeContact) {
      renderedContactIdRef.current = null;
      prevTimelineTailKeyRef.current = '';
      return;
    }
    // 切换联系人但新联系人的 timeline 尚未返回时保持静止，等 activeContact 与 selectedId 对齐后再一次性瞬时置底
    if (selectedId !== null && activeContact.id !== selectedId) {
      return;
    }
    const el = timelineScrollRef.current;
    if (!el) return;

    const lastEntry = timelineEntries[timelineEntries.length - 1];
    const lastEntryIdentity = lastEntry
      ? lastEntry.clientKey ||
        `${lastEntry.kind}-${lastEntry.kind === 'message' ? lastEntry.msg.id : lastEntry.fu.id}`
      : 'empty';
    const tailKey = `${lastEntryIdentity}:${timelineEntries.length}`;

    // 首次进入或切换到新的客户会话：在浏览器首帧绘制前同步直接置底，不播放从顶部往下刷的动画
    if (renderedContactIdRef.current !== activeContact.id) {
      renderedContactIdRef.current = activeContact.id;
      prevTimelineTailKeyRef.current = tailKey;
      forceScrollBottomRef.current = false;
      pendingPrependAnchorRef.current = null;
      isNearBottomRef.current = true;
      el.scrollTop = el.scrollHeight;
      lastScrollTopRef.current = el.scrollTop;
      return;
    }

    const prependAnchor = pendingPrependAnchorRef.current;
    if (prependAnchor && prependAnchor.contactId === activeContact.id) {
      pendingPrependAnchorRef.current = null;
      const heightDelta = el.scrollHeight - prependAnchor.prevScrollHeight;
      el.scrollTop = Math.max(0, prependAnchor.prevScrollTop + heightDelta);
      lastScrollTopRef.current = el.scrollTop;
      prevTimelineTailKeyRef.current = tailKey;
      return;
    }

    // 停留在当前会话：本人主动发送/重试，或原本处于底部收到新消息时平滑跟到底部；向上翻阅历史且乐观消息转正（clientKey 不变）时不打断
    const forced = forceScrollBottomRef.current;
    forceScrollBottomRef.current = false;
    if (prevTimelineTailKeyRef.current !== tailKey || forced) {
      prevTimelineTailKeyRef.current = tailKey;
      if (forced || isNearBottomRef.current) {
        isNearBottomRef.current = true;
        el.scrollTo({ top: el.scrollHeight, behavior: 'smooth' });
        lastScrollTopRef.current = el.scrollTop;
      }
    }
  }, [activeContact?.id, selectedId, timelineEntries]);

  // Selected outbound channel & 24h window + cross-platform reachability calculation
  const selectedChannelObj = useMemo(
    () => sendableChannels.find((ch) => ch.id === selectedChannelId) || null,
    [sendableChannels, selectedChannelId]
  );

  const selectedReachMeta = useMemo(
    () =>
      selectedChannelObj
        ? channelWindows.find((w) => w.channel_id === selectedChannelObj.id) || null
        : null,
    [selectedChannelObj, channelWindows]
  );

  const blockedByReach = Boolean(
    selectedChannelObj && selectedReachMeta && selectedReachMeta.can_reach === false
  );
  const unreachableReason =
    selectedReachMeta?.unreachable_reason || '当前通道无法触达该客户，请切换其他已建联通道';

  const fallbackReachableChannel = useMemo(
    () =>
      sendableChannels.find((ch) => {
        const m = channelWindows.find((w) => w.channel_id === ch.id);
        return (
          m?.can_reach !== false &&
          (ch.channel_type !== 'waba_api' || (m?.window_remaining_sec || 0) > 0)
        );
      }) || null,
    [sendableChannels, channelWindows]
  );

  const fallbackUnlimitedChannel = useMemo(
    () =>
      sendableChannels.find((ch) => {
        const m = channelWindows.find((w) => w.channel_id === ch.id);
        return (
          ch.channel_type !== 'waba_api' &&
          ch.share_mode === 'bound_private' &&
          m?.can_reach !== false
        );
      }) ||
      sendableChannels.find((ch) => {
        const m = channelWindows.find((w) => w.channel_id === ch.id);
        return ch.channel_type !== 'waba_api' && m?.can_reach !== false;
      }) ||
      null,
    [sendableChannels, channelWindows]
  );

  const selectedWindowStatus = useMemo(() => {
    if (!selectedChannelObj) {
      return {
        tone: 'neutral' as const,
        label: '未选择发信账号',
        isUnlimited: false,
        blockedByWindow: false,
      };
    }
    if (selectedChannelObj.channel_type !== 'waba_api') {
      return {
        tone: 'emerald' as const,
        label:
          selectedChannelObj.share_mode === 'bound_private'
            ? '扫码私号 · 无 24h 限制'
            : '扫码主号 · 无 24h 限制',
        isUnlimited: true,
        blockedByWindow: false,
      };
    }
    const meta = channelWindows.find((w) => w.channel_id === selectedChannelObj.id);
    if (meta && meta.window_remaining_sec > 0) {
      return {
        tone: 'emerald' as const,
        label: `API 24h 窗口余 ${formatRemainingWindow(meta.window_remaining_sec)}`,
        isUnlimited: false,
        blockedByWindow: false,
      };
    }
    if (meta && meta.has_inbound) {
      return {
        tone: 'amber' as const,
        label: 'API 24h 免费窗口已超时',
        isUnlimited: false,
        blockedByWindow: true,
      };
    }
    return {
      tone: 'amber' as const,
      label: 'API 待客户首响解锁窗口',
      isUnlimited: false,
      blockedByWindow: true,
    };
  }, [selectedChannelObj, channelWindows, clockTick]);

  const isContactReady = Boolean(
    selectedId && activeContact && activeContact.id === selectedId
  );
  const syncedActiveContact = isContactReady ? activeContact : null;
  const composerSwitching = Boolean(selectedId && !isContactReady);

  const composerBlocked =
    composerSwitching || selectedWindowStatus.blockedByWindow || blockedByReach;

  const canDropFile = Boolean(
    syncedActiveContact?.owner_user_id && composerMode === 'reply' && !composerBlocked
  );

  useEffect(() => {
    dragDepthRef.current = 0;
    setIsDraggingFile(false);
  }, [selectedId, composerMode, composerBlocked]);

  useEffect(() => {
    if (!isDraggingFile) return;
    const resetDrag = () => {
      dragDepthRef.current = 0;
      setIsDraggingFile(false);
    };
    const onWindowKeyDown = (ev: KeyboardEvent) => {
      if (ev.key === 'Escape') resetDrag();
    };
    const onWindowDragLeave = (ev: DragEvent) => {
      if (
        !ev.relatedTarget &&
        (ev.clientX <= 0 ||
          ev.clientY <= 0 ||
          ev.clientX >= window.innerWidth ||
          ev.clientY >= window.innerHeight)
      ) {
        resetDrag();
      }
    };
    window.addEventListener('drop', resetDrag);
    window.addEventListener('dragend', resetDrag);
    window.addEventListener('blur', resetDrag);
    window.addEventListener('keydown', onWindowKeyDown);
    window.addEventListener('dragleave', onWindowDragLeave);
    return () => {
      window.removeEventListener('drop', resetDrag);
      window.removeEventListener('dragend', resetDrag);
      window.removeEventListener('blur', resetDrag);
      window.removeEventListener('keydown', onWindowKeyDown);
      window.removeEventListener('dragleave', onWindowDragLeave);
    };
  }, [isDraggingFile]);

  const isColdQrChannel = (ch?: WAChannel | null): boolean => {
    if (!ch || !syncedActiveContact) return false;
    if (ch.channel_type === 'waba_api' || ch.device_note === 'SIMULATED') {
      return false;
    }
    if (confirmedColdPairsRef.current.has(`${syncedActiveContact.id}:${ch.id}`)) return false;
    if (messages.some((m) => m.channel_id === ch.id && m.ack_status !== 'blocked')) return false;
    const winMeta = channelWindows.find((w) => w.channel_id === ch.id);
    if (winMeta?.has_history) return false;
    if (
      optimisticOutbounds.some(
        (o) =>
          o.contactId === syncedActiveContact.id &&
          o.channelId === ch.id &&
          o.status !== 'blocked' &&
          o.status !== 'failed'
      )
    ) {
      return false;
    }
    return true;
  };

  // Group seats by group_name for Column 1
  const groupedSeats = useMemo(() => {
    const seats = treeData?.seats || [];
    const map = new Map<string, InboxSeatNode[]>();
    for (const s of seats) {
      const grp = s.group_name || '一线销售组';
      const arr = map.get(grp) || [];
      arr.push(s);
      map.set(grp, arr);
    }
    return Array.from(map.entries()).map(([groupName, members]) => ({
      groupName,
      members,
      totalCount: members.reduce((acc, m) => acc + m.contact_count, 0),
    }));
  }, [treeData]);

  // Save customer display_name inline
  const saveDisplayName = async () => {
    if (!syncedActiveContact) return;
    const targetId = syncedActiveContact.id;
    const trimmed = nameDraft.trim();
    setEditingName(false);
    if (!trimmed || trimmed === syncedActiveContact.display_name) {
      setNameDraft(syncedActiveContact.display_name);
      return;
    }
    try {
      const res = await apiFetch<{ contact: ContactItem }>(
        `/api/v1/contacts/${targetId}`,
        {
          method: 'PATCH',
          body: JSON.stringify({ display_name: trimmed }),
        }
      );
      setActiveContact((prev) =>
        prev && prev.id === targetId ? { ...prev, display_name: res.contact.display_name } : prev
      );
      await loadContacts();
      toast.success('客户备注名已更新');
    } catch (err: any) {
      toast.error(err.message || '修改客户名称失败');
    }
  };

  // Save customer email inline
  const saveEmail = async () => {
    if (!syncedActiveContact) return;
    const targetId = syncedActiveContact.id;
    const trimmed = emailDraft.trim();
    setEditingEmail(false);
    if (trimmed.includes('*')) {
      setEmailDraft(syncedActiveContact.email || '');
      return;
    }
    if (trimmed === (syncedActiveContact.email || '')) return;
    try {
      const res = await apiFetch<{ contact: ContactItem }>(
        `/api/v1/contacts/${targetId}`,
        {
          method: 'PATCH',
          body: JSON.stringify({ email: trimmed }),
        }
      );
      setActiveContact((prev) =>
        prev && prev.id === targetId ? { ...prev, email: res.contact.email } : prev
      );
      setContacts((prev) =>
        prev.map((c) => (c.id === targetId ? { ...c, email: res.contact.email } : c))
      );
      toast.success('客户邮箱已更新');
    } catch (err: any) {
      toast.error(err.message || '保存邮箱失败');
    }
  };

  // Qualification & value-tier toggle (未定级 / 重点 / 有效 / 待培育 / 无效)
  const handleQualChange = async (qual: QualStatus) => {
    if (
      !syncedActiveContact ||
      (normalizeQual(syncedActiveContact.qual_status) === qual &&
        !(qual === 'invalid' && syncedActiveContact.owner_user_id))
    ) {
      return;
    }
    const targetId = syncedActiveContact.id;
    const canManagePool =
      user?.role === 'admin' ||
      !syncedActiveContact.owner_user_id ||
      syncedActiveContact.owner_user_id === user?.id;
    if (qual === 'invalid' && canManagePool) {
      await handleMoveToPool('pool_invalid', true);
      return;
    }
    const prevQual = normalizeQual(syncedActiveContact.qual_status);
    setActiveContact((prev) =>
      prev && prev.id === targetId ? { ...prev, qual_status: qual } : prev
    );
    setContacts((prev) =>
      prev.map((c) => (c.id === targetId ? { ...c, qual_status: qual } : c))
    );
    try {
      await apiFetch(`/api/v1/contacts/${targetId}`, {
        method: 'PATCH',
        body: JSON.stringify({ qual_status: qual }),
      });
      if (qual === 'key') {
        toast.success('已标记为「重点客户」，归入左侧「重点客户池」');
      } else if (qual === 'valid') {
        toast.success('已标记为「有效客户」，归入左侧「有效跟进池」');
      } else if (qual === 'nurture') {
        toast.success('已移入「待培育池」，并从「我的会话」自动降噪');
      } else if (qual === 'unprocessed') {
        toast.success('已恢复为「未定级」常规跟进状态');
      } else {
        toast.success(`客户分层已更新为「${getQualLabel(qual)}」`);
      }
      await Promise.all([loadInboxTree(), loadTimeline(targetId, false)]);
    } catch (err: any) {
      setActiveContact((prev) =>
        prev && prev.id === targetId ? { ...prev, qual_status: prevQual } : prev
      );
      await loadContacts();
      toast.error(err.message || '更新客户分层失败');
    }
  };

  // Explicit CRM Enrollment Modal helpers
  const openEnrollModal = () => {
    if (!syncedActiveContact) return;
    const defStage = stageDict.find((s) => s.is_default) || stageDict[0];
    setEnrollNameDraft(syncedActiveContact.display_name || '');
    setEnrollStageDraft(defStage?.key || syncedActiveContact.stage || 'following');
    setEnrollModalOpen(true);
  };

  const handleConfirmEnrollCrm = async (e?: React.FormEvent) => {
    if (e) e.preventDefault();
    if (!syncedActiveContact || enrollingCrm) return;
    const targetId = syncedActiveContact.id;
    setEnrollingCrm(true);
    try {
      const res = await apiFetch<{ contact: ContactItem }>(
        `/api/v1/contacts/${targetId}/crm-archive`,
        {
          method: 'POST',
          body: JSON.stringify({
            archived: true,
            display_name: enrollNameDraft.trim() || undefined,
            stage: enrollStageDraft || undefined,
          }),
        }
      );
      const updated = res.contact;
      setActiveContact((prev) => (prev && prev.id === targetId ? { ...prev, ...updated } : prev));
      setContacts((prev) =>
        prev.map((c) => (c.id === targetId ? { ...c, ...updated } : c))
      );
      setEnrollModalOpen(false);
      toast.success(`已将「${updated.display_name}」正式建档入驻客户资产 CRM`);
      await Promise.all([loadInboxTree(), loadTimeline(targetId, false)]);
    } catch (err: any) {
      toast.error(err.message || '建档入库失败');
    } finally {
      setEnrollingCrm(false);
    }
  };

  // AI Takeover toggle
  const handleToggleAITakeover = async () => {
    if (!syncedActiveContact) return;
    const targetId = syncedActiveContact.id;
    const nextVal = !syncedActiveContact.ai_takeover;
    setActiveContact((prev) =>
      prev && prev.id === targetId ? { ...prev, ai_takeover: nextVal } : prev
    );
    setContacts((prev) =>
      prev.map((c) => (c.id === targetId ? { ...c, ai_takeover: nextVal } : c))
    );
    try {
      await apiFetch(`/api/v1/contacts/${targetId}`, {
        method: 'PATCH',
        body: JSON.stringify({ ai_takeover: nextVal }),
      });
      toast.info(nextVal ? '已开启 AI 自动托管应答' : '已切回人工接待模式');
      await Promise.all([loadInboxTree(), loadTimeline(targetId, false)]);
    } catch (err: any) {
      setActiveContact((prev) =>
        prev && prev.id === targetId ? { ...prev, ai_takeover: !nextVal } : prev
      );
      toast.error(err.message || '切换 AI 托管失败');
    }
  };

  // On-demand older history sync from primary phone
  const handleSyncOlderHistory = async (forceRetry = false) => {
    if (!syncedActiveContact || syncingOlderHistory) return;
    const targetId = syncedActiveContact.id;
    if (forceRetry) {
      setHistoryExhaustedMap((prev) => {
        const next = { ...prev };
        delete next[targetId];
        return next;
      });
    }
    setSyncingOlderHistory(true);
    try {
      const res = await apiFetch<{
        ok: boolean;
        code?: string;
        synced_count: number;
        total_received?: number;
        end_of_history?: boolean;
        pending?: boolean;
        message?: string;
      }>(`/api/v1/contacts/${targetId}/history-sync`, {
        method: 'POST',
        body: JSON.stringify({ count: 50 }),
      });

      if (res.synced_count > 0) {
        const scrollEl = timelineScrollRef.current;
        if (scrollEl && renderedContactIdRef.current === targetId && selectedIdRef.current === targetId) {
          pendingPrependAnchorRef.current = {
            contactId: targetId,
            prevScrollHeight: scrollEl.scrollHeight,
            prevScrollTop: scrollEl.scrollTop,
          };
        }
        toast.success(res.message || `已从主手机同步 ${res.synced_count} 条更早的历史消息`);
        await Promise.all([loadTimeline(targetId, false), loadContacts()]);
      } else if (res.pending) {
        toast.info(res.message || '已向主手机发送拉取请求，手机在线响应后将自动同步并刷新');
      } else if (res.code === 'NO_ANCHOR_MESSAGE') {
        toast.info(res.message || '该会话暂无锚点消息，待产生新消息后即可向前拉取更早历史');
      } else {
        setHistoryExhaustedMap((prev) => ({ ...prev, [targetId]: true }));
        toast.info(res.message || '已加载主手机可同步的全部更早历史消息');
      }
    } catch (err: any) {
      toast.error(err.message || '从手机拉取更早消息失败');
    } finally {
      setSyncingOlderHistory(false);
    }
  };

  // Pin toggle
  const handleTogglePin = async () => {
    if (!syncedActiveContact) return;
    const targetId = syncedActiveContact.id;
    const nextVal = !syncedActiveContact.is_pinned;
    setActiveContact((prev) =>
      prev && prev.id === targetId ? { ...prev, is_pinned: nextVal } : prev
    );
    try {
      await apiFetch(`/api/v1/contacts/${targetId}`, {
        method: 'PATCH',
        body: JSON.stringify({ is_pinned: nextVal }),
      });
      await loadContacts();
      toast.info(nextVal ? '已置顶该会话' : '已取消会话置顶');
    } catch (err: any) {
      setActiveContact((prev) =>
        prev && prev.id === targetId ? { ...prev, is_pinned: !nextVal } : prev
      );
      toast.error(err.message || '置顶操作失败');
    }
  };

  // Pool claim / release / move
  const handlePoolAction = async (action: 'claim' | 'release') => {
    if (!syncedActiveContact || poolBusy) return;
    const targetId = syncedActiveContact.id;
    setPoolBusy(true);
    try {
      const res = await apiFetch<{ message: string }>(`/api/v1/contacts/${targetId}/pool`, {
        method: 'POST',
        body: JSON.stringify({ action }),
      });
      setPoolMenuOpen(false);
      toast.success(
        res.message || (action === 'claim' ? '已接入会话并锁定归属' : '已退回待分配公海')
      );
      await Promise.all([
        loadTimeline(targetId, false),
        loadContacts(),
        loadInboxTree(),
      ]);
    } catch (err: any) {
      toast.error(err.message || '公海流转失败');
    } finally {
      setPoolBusy(false);
    }
  };

  const handleMoveToPool = async (targetPool: PoolTargetKey, releaseOwnerOverride?: boolean) => {
    if (!syncedActiveContact || poolBusy) return;
    const targetId = syncedActiveContact.id;
    setPoolBusy(true);
    const opt = POOL_MOVE_OPTIONS.find((item) => item.key === targetPool);
    const releaseOwner =
      typeof releaseOwnerOverride === 'boolean'
        ? releaseOwnerOverride
        : opt?.defaultRelease
        ? true
        : poolReleaseOwner;
    try {
      const res = await apiFetch<{ contact?: ContactItem; message: string }>(
        `/api/v1/contacts/${targetId}/pool`,
        {
          method: 'POST',
          body: JSON.stringify({
            action: 'move',
            target_pool: targetPool,
            release_owner: releaseOwner,
          }),
        }
      );
      setPoolMenuOpen(false);
      setPoolReleaseOwner(false);
      toast.success(res.message || `已移入「${opt?.label || '流转池'}」`);
      await Promise.all([
        loadTimeline(targetId, false),
        loadContacts(),
        loadInboxTree(),
      ]);
    } catch (err: any) {
      toast.error(err.message || '移入流转池失败');
    } finally {
      setPoolBusy(false);
    }
  };

  const pumpWhisperQueue = async () => {
    if (whisperWorkerBusyRef.current) return;
    whisperWorkerBusyRef.current = true;
    try {
      while (whisperQueueRef.current.length > 0) {
        const task = whisperQueueRef.current.shift()!;
        if (!optimisticWhispersRef.current.some((it) => it.tempId === task.tempId)) {
          continue;
        }
        try {
          const res = await apiFetch<{ follow_up: ContactFollowUp }>(
            `/api/v1/contacts/${task.contactId}/followups`,
            {
              method: 'POST',
              body: JSON.stringify({ content: task.content, entry_type: task.entryType }),
            }
          );
          const confirmed = res.follow_up;
          const confirmedEpoch = ++syncEpochRef.current;
          setBoundedClientKey(clientKeyByFollowUpIdRef.current, confirmed.id, task.clientKey);
          recordRecentConfirmed(
            recentConfirmedFollowUpsRef.current,
            task.contactId,
            confirmed,
            confirmedEpoch,
            true
          );
          if (
            selectedIdRef.current === task.contactId &&
            activeContactRef.current?.id === task.contactId &&
            pendingResetContactIdRef.current !== task.contactId
          ) {
            setFollowUps((prev) =>
              prev.some((f) => f.id === confirmed.id)
                ? prev
                : [confirmed, ...prev].slice(0, MAX_FOLLOWUPS_LIMIT)
            );
          }
          if (confirmed.entry_type === 'whisper') {
            markWhisperRead(task.contactId, confirmed.id);
          }
          updateOptimisticWhispers((prev) => prev.filter((item) => item.tempId !== task.tempId));
          toast.success(
            confirmed.entry_type === 'manual'
              ? '跟进小记已写入时间轴（仅内部可见）'
              : '内部批注已写入时间轴（已同步提醒相关负责人）'
          );
        } catch (err: any) {
          const reason =
            err?.message ||
            (task.entryType === 'manual' ? '保存跟进小记失败' : '保存内部批注失败');
          updateOptimisticWhispers((prev) =>
            prev.map((item) =>
              item.tempId === task.tempId
                ? { ...item, status: 'failed', errorReason: reason }
                : item
            )
          );
          toast.error(reason);
        }
      }
    } finally {
      whisperWorkerBusyRef.current = false;
    }
  };

  // Submit follow-up note or internal whisper from Composer Pod with optimistic UI & immediate clear
  const enqueueWhisperSend = (mode: 'manual' | 'whisper') => {
    if (!syncedActiveContact) return;
    const targetContactId = syncedActiveContact.id;
    const content = (whisperDraftByContactRef.current[targetContactId] ?? '').trim();
    if (!content) {
      toast.error(mode === 'manual' ? '请输入跟进小记内容' : '请输入内部批注内容');
      return;
    }
    const tempId = nextTempIdRef.current--;
    const item: OptimisticWhisperItem = {
      tempId,
      clientKey: `opt-fu-${Math.abs(tempId)}`,
      contactId: targetContactId,
      authorUserId: user?.id,
      authorName: user?.display_name || user?.username || '我',
      entryType: mode,
      content,
      createdAt: new Date().toISOString(),
      status: 'sending',
    };
    setWhisperDraftForContact(targetContactId, '');
    if (followUpFilter !== 'all' && followUpFilter !== mode) {
      setFollowUpFilter(mode);
    }
    forceScrollBottomRef.current = true;
    updateOptimisticWhispers((prev) => [...prev, item]);
    whisperQueueRef.current.push(item);
    void pumpWhisperQueue();
    window.requestAnimationFrame(() => composerTextareaRef.current?.focus());
  };

  const handleRetryOptimisticWhisper = (tempId: number) => {
    const target = optimisticWhispersRef.current.find((it) => it.tempId === tempId);
    if (!target || target.status !== 'failed') return;
    const retried: OptimisticWhisperItem = {
      ...target,
      status: 'sending',
      errorReason: undefined,
      createdAt: new Date().toISOString(),
    };
    forceScrollBottomRef.current = true;
    updateOptimisticWhispers((prev) =>
      prev.map((it) => (it.tempId === tempId ? retried : it))
    );
    whisperQueueRef.current.push(retried);
    void pumpWhisperQueue();
  };

  const handleReEditOptimisticWhisper = (tempId: number) => {
    const target = optimisticWhispersRef.current.find((it) => it.tempId === tempId);
    if (!target) return;
    updateOptimisticWhispers((prev) => prev.filter((it) => it.tempId !== tempId));
    setWhisperDraftForContact(target.contactId, (prev) =>
      prev.trim() ? `${prev}\n${target.content}` : target.content
    );
    if (selectedIdRef.current === target.contactId) {
      setComposerMode(target.entryType);
      window.requestAnimationFrame(() => composerTextareaRef.current?.focus());
    }
  };

  const handleDismissOptimisticWhisper = (tempId: number) => {
    updateOptimisticWhispers((prev) => prev.filter((it) => it.tempId !== tempId));
  };

  // Toggle or add/remove tags
  const updateContactTags = async (nextTags: string[]) => {
    if (!syncedActiveContact) return;
    const targetId = syncedActiveContact.id;
    const clean = Array.from(new Set(nextTags.map((t) => t.trim()).filter(Boolean))).slice(0, 12);
    setActiveContact((prev) => (prev && prev.id === targetId ? { ...prev, tags: clean } : prev));
    setContacts((prev) =>
      prev.map((c) => (c.id === targetId ? { ...c, tags: clean } : c))
    );
    try {
      await apiFetch(`/api/v1/contacts/${targetId}`, {
        method: 'PATCH',
        body: JSON.stringify({ tags: clean }),
      });
    } catch (err: any) {
      toast.error(err.message || '保存标签失败');
      await loadTimeline(targetId, false);
      await loadContacts();
    }
  };

  const handleToggleTag = (tag: string) => {
    if (!activeContact) return;
    const curr = activeContact.tags || [];
    if (curr.includes(tag)) {
      updateContactTags(curr.filter((t) => t !== tag));
    } else {
      updateContactTags([...curr, tag]);
    }
  };

  const handleQuickCreateDictTagAndApply = async () => {
    const label = tagSearchQuery.trim();
    if (!label || !activeContact || user?.role !== 'admin' || creatingDictTag) return;
    setCreatingDictTag(true);
    try {
      const nextDict: TagDictItem[] = [
        ...tagDict,
        {
          label,
          color: newDictTagColor,
          sort_order: tagDict.length + 1,
        },
      ];
      const res = await apiFetch<{ tags: TagDictItem[] }>('/api/v1/dictionaries/tags', {
        method: 'PUT',
        body: JSON.stringify({ tags: nextDict }),
      });
      setTagDict(res.tags);
      setTagSearchQuery('');
      const curr = activeContact.tags || [];
      if (!curr.includes(label)) {
        await updateContactTags([...curr, label]);
      }
      toast.success(`已将「${label}」新增至客户标签字典并贴上`);
    } catch (err: any) {
      toast.error(err.message || '新增字典标签失败');
    } finally {
      setCreatingDictTag(false);
    }
  };

  // Debounced auto-save for customer fixed notes
  const persistNotes = async (contactId: number, val: string) => {
    if (selectedIdRef.current !== contactId || activeContactRef.current?.id !== contactId) return;
    setNotesSaveState('saving');
    try {
      await apiFetch(`/api/v1/contacts/${contactId}`, {
        method: 'PATCH',
        body: JSON.stringify({ notes: val }),
      });
      setActiveContact((prev) => (prev && prev.id === contactId ? { ...prev, notes: val } : prev));
      setContacts((prev) => prev.map((c) => (c.id === contactId ? { ...c, notes: val } : c)));
      if (selectedIdRef.current === contactId) {
        setNotesSaveState('saved');
      }
    } catch {
      if (selectedIdRef.current === contactId) {
        setNotesSaveState('idle');
      }
    }
  };

  const handleNotesChange = (val: string) => {
    if (!syncedActiveContact) return;
    setNotesDraft(val);
    const cid = syncedActiveContact.id;
    if (notesDebounceRef.current) {
      window.clearTimeout(notesDebounceRef.current);
    }
    setNotesSaveState('saving');
    notesDebounceRef.current = window.setTimeout(() => {
      persistNotes(cid, val);
    }, 650);
  };

  // Bubble hover actions: Quote / Toggle or Translate / Excerpt to Notes / Copy
  const handleQuoteBubble = (m: TimelineMessage) => {
    if (!syncedActiveContact) return;
    if (!syncedActiveContact.owner_user_id) {
      toast.info('请先点击下方「接入会话」锁定归属后再引用回复');
      return;
    }
    const senderLabel =
      m.direction === 'out'
        ? m.sender_name || '我方'
        : syncedActiveContact.is_group
        ? m.participant_name || m.sender_phone || '群成员'
        : syncedActiveContact.display_name;
    setQuotedMsg({
      id: m.id,
      sender: senderLabel,
      text: m.content,
    });
    setComposerMode('reply');
    window.setTimeout(() => composerTextareaRef.current?.focus(), 40);
  };

  const handleToggleBubbleTranslation = async (m: TimelineMessage) => {
    const hasExisting = Boolean(m.translated_text || adhocTranslations[m.id]);
    const isHidden = !!hiddenTransMsgIds[m.id];

    if (hasExisting) {
      setHiddenTransMsgIds((prev) => ({ ...prev, [m.id]: !isHidden }));
      return;
    }

    if (translatingMsgIds[m.id] || !activeContact) return;
    setTranslatingMsgIds((prev) => ({ ...prev, [m.id]: true }));
    try {
      const res = await apiFetch<{ translated_text: string }>('/api/v1/ai/translate', {
        method: 'POST',
        body: JSON.stringify({
          text: m.content,
          target_lang:
            m.direction === 'in'
              ? 'Chinese'
              : targetLang === OUTBOUND_LANG_RAW
              ? 'English'
              : targetLang,
          contact_id: activeContact.id,
        }),
      });
      setAdhocTranslations((prev) => ({ ...prev, [m.id]: res.translated_text }));
      setHiddenTransMsgIds((prev) => ({ ...prev, [m.id]: false }));
      if (!showTranslations) setShowTranslations(true);
    } catch (err: any) {
      toast.error(err.message || '单条重译失败');
    } finally {
      setTranslatingMsgIds((prev) => ({ ...prev, [m.id]: false }));
    }
  };

  const handleExcerptToNotes = (m: TimelineMessage) => {
    if (!syncedActiveContact) return;
    const targetId = syncedActiveContact.id;
    const shownTrans = adhocTranslations[m.id] || m.translated_text;
    const snippetBody = shownTrans ? `${m.content} (${shownTrans})` : m.content;
    const stamp = formatFollowUpTime(m.sent_at);
    const line = `[摘录 ${stamp}] ${snippetBody}`;
    const nextNotes = notesDraft.trim() ? `${notesDraft.trim()}\n${line}` : line;
    setNotesDraft(nextNotes);
    if (notesDebounceRef.current) {
      window.clearTimeout(notesDebounceRef.current);
    }
    persistNotes(targetId, nextNotes);
    setRightDrawerTab('profile');
    setAccOpen((prev) => ({ ...prev, notes: true }));
    if (!profileDrawerOpen) {
      toggleProfileDrawer();
    }
    toast.success('已摘录写入右侧「固定备注」');
  };

  const isRawSend = targetLang === OUTBOUND_LANG_RAW;

  useEffect(() => {
    if (!syncedActiveContact) {
      setActiveInboxContext(null);
      return;
    }

    let lastInbound = '';
    for (let i = messages.length - 1; i >= 0; i--) {
      const m = messages[i];
      if (m.direction === 'in' && m.content?.trim()) {
        lastInbound = m.content.trim();
        break;
      }
    }

    let handoffReason = '';
    if (!syncedActiveContact.ai_takeover) {
      let latestHandoff: ContactFollowUp | null = null;
      let latestHandoffMs = 0;
      for (const fu of followUps) {
        if (
          fu.entry_type === 'system' &&
          fu.content.includes('AI 自动托管请求人工介入')
        ) {
          const ts = Date.parse(fu.created_at) || 0;
          if (!latestHandoff || ts >= latestHandoffMs) {
            latestHandoff = fu;
            latestHandoffMs = ts;
          }
        }
      }
      if (latestHandoff) {
        const hasLaterHumanOut = messages.some(
          (m) =>
            m.direction === 'out' &&
            m.source !== 'ai' &&
            (Date.parse(m.sent_at) || 0) > latestHandoffMs
        );
        if (!hasLaterHumanOut) {
          handoffReason = latestHandoff.content
            .replace(/^🤖\s*AI\s*自动托管请求人工介入（已暂停自动回复）：\s*/, '')
            .trim();
        }
      }
    }

    setActiveInboxContext({
      contactId: syncedActiveContact.id,
      displayName: syncedActiveContact.display_name,
      primaryPhone: syncedActiveContact.primary_phone,
      countryCode: syncedActiveContact.country_code,
      stage: syncedActiveContact.stage,
      qualStatus: syncedActiveContact.qual_status,
      aiTakeover: Boolean(syncedActiveContact.ai_takeover),
      targetLang,
      isGroup: Boolean(syncedActiveContact.is_group),
      lastInboundText: lastInbound || undefined,
      handoffReason: handoffReason || undefined,
    });
  }, [syncedActiveContact, targetLang, messages, followUps, setActiveInboxContext]);

  useEffect(() => {
    if (!composerFillRequest || !syncedActiveContact) return;
    if (composerFillRequest.contactId && composerFillRequest.contactId !== syncedActiveContact.id) {
      return;
    }

    const targetContactId = syncedActiveContact.id;
    setComposerMode('reply');
    invalidatePreviewTranslation();
    const zh = (composerFillRequest.chineseText || '').trim();
    const fl = (composerFillRequest.finalText || '').trim();
    if (isRawSend) {
      setDraftForContact(targetContactId, fl || zh);
    } else if (zh && fl && zh !== fl) {
      setDraftForContact(targetContactId, zh);
      if (translateMode === 'preview') {
        previewMetaRef.current = {
          contactId: targetContactId,
          sourceDraft: zh,
          targetLang: targetLangRef.current,
        };
        setPreviewTranslated(fl);
      }
    } else {
      setDraftForContact(targetContactId, zh || fl);
    }

    clearComposerFillRequest();
    toast.success('已填入回复输入框，可直接修改或发送');
    window.requestAnimationFrame(() => composerTextareaRef.current?.focus());
  }, [
    composerFillRequest,
    syncedActiveContact,
    isRawSend,
    translateMode,
    clearComposerFillRequest,
    setDraftForContact,
    invalidatePreviewTranslation,
  ]);

  const activeLangLabel = useMemo(
    () => resolveOutboundLangLabel(targetLang, langDict),
    [targetLang, langDict]
  );

  const isCustomTargetLang = useMemo(
    () =>
      !isRawSend &&
      !langDict.some((item) => item.code.toLowerCase() === targetLang.trim().toLowerCase()),
    [isRawSend, langDict, targetLang]
  );

  const filteredLangDict = useMemo(() => {
    const q = langSearchQuery.trim().toLowerCase();
    if (!q) return langDict;
    return langDict.filter(
      (item) =>
        item.label.toLowerCase().includes(q) || item.code.toLowerCase().includes(q)
    );
  }, [langDict, langSearchQuery]);

  const trimmedLangQuery = langSearchQuery.trim();
  const hasExactDictLangMatch = useMemo(() => {
    if (!trimmedLangQuery) return true;
    const q = trimmedLangQuery.toLowerCase();
    return (
      q === '原文' ||
      q === '原文发送' ||
      q === OUTBOUND_LANG_RAW.toLowerCase() ||
      langDict.some(
        (item) =>
          item.code.toLowerCase() === q || item.label.toLowerCase() === q
      )
    );
  }, [trimmedLangQuery, langDict]);

  const selectOutboundLang = async (nextLang: string) => {
    if (!syncedActiveContact) return;
    const clean = nextLang.trim() || OUTBOUND_LANG_RAW;
    const targetContactId = syncedActiveContact.id;
    targetLangRef.current = clean;
    setTargetLang(clean);
    invalidatePreviewTranslation();
    setLangMenuOpen(false);
    setLangSearchQuery('');
    setActiveContact((prev) =>
      prev && prev.id === targetContactId ? { ...prev, preferred_lang: clean } : prev
    );
    setContacts((prev) =>
      prev.map((c) => (c.id === targetContactId ? { ...c, preferred_lang: clean } : c))
    );
    try {
      await apiFetch(`/api/v1/contacts/${targetContactId}`, {
        method: 'PATCH',
        body: JSON.stringify({ preferred_lang: clean }),
      });
    } catch {
      // Keep UI selection active even if background preference sync fails
    }
  };

  const handleAddCustomLangToDict = async (customLang: string) => {
    const clean = customLang.trim();
    if (!clean || clean === OUTBOUND_LANG_RAW || savingDictLang) return;
    if (langDict.length >= 32) {
      toast.error('常用翻译语言最多支持配置 32 种');
      return;
    }
    setSavingDictLang(true);
    try {
      const nextList: LangDictItem[] = [
        ...langDict,
        {
          code: clean,
          label: clean,
          is_default: false,
          sort_order: langDict.length + 1,
        },
      ];
      const res = await apiFetch<{ languages: LangDictItem[] }>(
        '/api/v1/dictionaries/languages',
        {
          method: 'PUT',
          body: JSON.stringify({ languages: nextList }),
        }
      );
      setLangDict(res.languages);
      toast.success(`已将「${clean}」存入团队常用语言字典`);
      await selectOutboundLang(clean);
    } catch (err: any) {
      toast.error(err.message || '加入常用语言字典失败');
    } finally {
      setSavingDictLang(false);
    }
  };

  const scheduleRevokeBlobUrl = (url: string, delayMs = 5000) => {
    if (!url) return;
    if (delayMs <= 0) {
      URL.revokeObjectURL(url);
      return;
    }
    const timer = window.setTimeout(() => {
      URL.revokeObjectURL(url);
      blobRevokeTimersRef.current = blobRevokeTimersRef.current.filter((id) => id !== timer);
    }, delayMs);
    blobRevokeTimersRef.current.push(timer);
  };

  const handlePreviewTranslate = async () => {
    if (!syncedActiveContact || isRawSend) return;
    const reqContactId = syncedActiveContact.id;
    const reqDraft = (draftByContactRef.current[reqContactId] ?? '').trim();
    const reqTargetLang = targetLangRef.current;
    if (!reqDraft) return;
    const reqSeq = ++previewTranslateSeqRef.current;
    translatingReqSeqRef.current = reqSeq;
    setTranslating(true);
    try {
      const res = await apiFetch<{ translated_text: string; target_lang: string }>(
        '/api/v1/ai/translate',
        {
          method: 'POST',
          body: JSON.stringify({
            text: reqDraft,
            target_lang: reqTargetLang,
            contact_id: reqContactId,
          }),
        }
      );
      if (
        reqSeq !== previewTranslateSeqRef.current ||
        selectedIdRef.current !== reqContactId ||
        activeContactRef.current?.id !== reqContactId ||
        (draftByContactRef.current[reqContactId] ?? '').trim() !== reqDraft ||
        targetLangRef.current !== reqTargetLang
      ) {
        return;
      }
      previewMetaRef.current = {
        contactId: reqContactId,
        sourceDraft: reqDraft,
        targetLang: reqTargetLang,
      };
      setPreviewTranslated(res.translated_text);
    } catch (err: any) {
      if (reqSeq === previewTranslateSeqRef.current && selectedIdRef.current === reqContactId) {
        toast.error(err.message || '翻译请求失败');
      }
    } finally {
      if (translatingReqSeqRef.current === reqSeq) {
        setTranslating(false);
      }
    }
  };

  const pumpOutboundQueue = async () => {
    if (outboundWorkerBusyRef.current) return;
    outboundWorkerBusyRef.current = true;
    try {
      while (outboundQueueRef.current.length > 0) {
        const task = outboundQueueRef.current.shift()!;
        if (!optimisticOutboundsRef.current.some((it) => it.tempId === task.tempId)) {
          continue;
        }
        try {
          let confirmedMsg: TimelineMessage;
          if (task.file) {
            const fd = new FormData();
            fd.append('channel_id', String(task.channelId));
            fd.append('file', task.file);
            if (task.contentToSend.trim()) {
              fd.append('caption', task.contentToSend.trim());
            }
            if (task.origNote.trim()) {
              fd.append('original_note', task.origNote.trim());
            }
            if (task.quotePreview) {
              fd.append('quote_preview', task.quotePreview);
            }
            fd.append('auto_translate', task.autoTrans ? 'true' : 'false');
            fd.append('target_lang', task.targetLang);

            const res = await apiUpload<{ message: TimelineMessage }>(
              `/api/v1/contacts/${task.contactId}/media`,
              fd
            );
            confirmedMsg = res.message;
          } else {
            const res = await apiFetch<{ message: TimelineMessage }>(
              `/api/v1/contacts/${task.contactId}/messages`,
              {
                method: 'POST',
                body: JSON.stringify({
                  channel_id: task.channelId,
                  content: task.contentToSend.trim(),
                  quote_preview: task.quotePreview,
                  original_note: task.origNote,
                  auto_translate: task.autoTrans,
                  target_lang: task.targetLang,
                }),
              }
            );
            confirmedMsg = res.message;
          }

          const cachedAck = getCachedOutboundAck(confirmedMsg);
          const enrichedMsg: TimelineMessage = {
            ...confirmedMsg,
            ack_status: mergeAckStatus(confirmedMsg.ack_status, cachedAck),
            channel_name: confirmedMsg.channel_name || task.channelName,
            channel_type: confirmedMsg.channel_type || task.channelType,
            share_mode: confirmedMsg.share_mode || task.shareMode,
            sender_name: confirmedMsg.sender_name || task.senderName,
          };

          const confirmedEpoch = ++syncEpochRef.current;
          setBoundedClientKey(clientKeyByMsgIdRef.current, enrichedMsg.id, task.clientKey);
          markTimelineReqMutated(task.contactId, false, enrichedMsg.id);
          recordRecentConfirmed(
            recentConfirmedMsgsRef.current,
            task.contactId,
            enrichedMsg,
            confirmedEpoch,
            false,
            markTimelineReqCacheEvicted
          );

          if (
            selectedIdRef.current === task.contactId &&
            activeContactRef.current?.id === task.contactId &&
            pendingResetContactIdRef.current !== task.contactId
          ) {
            setMessages((prev) =>
              prev.some((m) => m.id === enrichedMsg.id)
                ? prev.map((m) => (m.id === enrichedMsg.id ? mergeTimelineMessage(m, enrichedMsg) : m))
                : [...prev, enrichedMsg]
            );
          }
          updateOptimisticOutbounds((prev) =>
            prev.filter((item) => item.tempId !== task.tempId)
          );
          if (task.localBlobUrl) {
            scheduleRevokeBlobUrl(task.localBlobUrl, 5000);
          }

          const wasUnassigned = !contactsRef.current.some(
            (c) => c.id === task.contactId && !!c.owner_user_id
          );
          const sentPreview =
            enrichedMsg.msg_type === 'image'
              ? enrichedMsg.content
                ? `[图片] ${enrichedMsg.content}`
                : '[图片]'
              : enrichedMsg.msg_type === 'video'
              ? `[视频] ${enrichedMsg.content.split('\n')[0]}`
              : enrichedMsg.msg_type === 'audio'
              ? `[音频] ${enrichedMsg.content.split('\n')[0]}`
              : enrichedMsg.msg_type === 'document'
              ? `[文件] ${enrichedMsg.content.split('\n')[0]}`
              : enrichedMsg.content;
          const trimmedPreview =
            sentPreview.length > 80 ? `${sentPreview.slice(0, 80)}...` : sentPreview;
          const sentAtMs = parseTimeMs(enrichedMsg.sent_at);
          const sentMsgId = enrichedMsg.id || 0;
          const prevContact = contactsRef.current.find((c) => c.id === task.contactId);
          const prevMeta = latestContactMsgMetaRef.current.get(task.contactId);
          const contactSummaryTsMs = parseTimeMs(prevContact?.last_msg_sent_at);
          const knownTsMs = Math.max(prevMeta?.tsMs || 0, contactSummaryTsMs);
          const knownMsgId =
            prevMeta && prevMeta.tsMs >= contactSummaryTsMs ? prevMeta.msgId : 0;
          const shouldAdvance = !isServerMsgOlder(sentAtMs, sentMsgId, knownTsMs, knownMsgId);

          const optEntry = optimisticSummaryBackupRef.current.get(task.contactId);
          if (optEntry) {
            optEntry.tempIds.delete(task.tempId);
            if (optEntry.tempIds.size === 0) {
              optimisticSummaryBackupRef.current.delete(task.contactId);
            } else if (shouldAdvance) {
              optEntry.backup = {
                last_msg_preview: trimmedPreview,
                last_msg_direction: 'out',
                last_msg_at: formatShortLocalTime(enrichedMsg.sent_at),
                last_msg_sent_at: enrichedMsg.sent_at || optEntry.backup.last_msg_sent_at,
                unreplied_minutes: 0,
                last_channel_mode: (enrichedMsg.share_mode ||
                  optEntry.backup.last_channel_mode) as ContactItem['last_channel_mode'],
                last_channel_type: (enrichedMsg.channel_type ||
                  optEntry.backup.last_channel_type) as ContactItem['last_channel_type'],
              };
            }
          }

          if (shouldAdvance) {
            if (sentAtMs > 0 || sentMsgId > 0) {
              latestContactMsgMetaRef.current.set(task.contactId, {
                tsMs: sentAtMs || knownTsMs,
                msgId: sentMsgId,
              });
            }
            recentContactSummaryRef.current.set(task.contactId, {
              tsMs: sentAtMs || knownTsMs,
              msgId: sentMsgId,
              eventEpoch: confirmedEpoch,
              last_msg_preview: trimmedPreview,
              last_msg_direction: 'out',
              last_msg_at: formatShortLocalTime(enrichedMsg.sent_at),
              last_msg_sent_at: enrichedMsg.sent_at || prevContact?.last_msg_sent_at,
              unreplied_minutes: 0,
              last_channel_mode: (enrichedMsg.share_mode ||
                prevContact?.last_channel_mode) as ContactItem['last_channel_mode'],
              last_channel_type: (enrichedMsg.channel_type ||
                prevContact?.last_channel_type) as ContactItem['last_channel_type'],
              hasSharedMain: Boolean(
                prevContact?.has_shared_main || enrichedMsg.share_mode === 'shared_main'
              ),
              hasPrivateChannel: Boolean(
                prevContact?.has_private_channel || enrichedMsg.share_mode === 'bound_private'
              ),
              hasWabaApi: Boolean(
                prevContact?.has_waba_api || enrichedMsg.channel_type === 'waba_api'
              ),
            });
          }

          const isActivelyReadOpen =
            selectedIdRef.current === task.contactId &&
            autoSelectedContactIdRef.current !== task.contactId;
          const hasNewerInboundSinceEnqueue =
            (lastInboundEventEpochRef.current.get(task.contactId) || 0) > task.enqueuedEpoch;
          const shouldClearUnread =
            isActivelyReadOpen || (shouldAdvance && !hasNewerInboundSinceEnqueue);
          if (shouldClearUnread) {
            lastContactReadEpochRef.current.set(task.contactId, confirmedEpoch);
            lastUnreadMutationEpochRef.current.set(task.contactId, confirmedEpoch);
          }

          bumpContactInList(
            task.contactId,
            (c) => ({
              ...c,
              owner_user_id: c.owner_user_id || user?.id,
              unread_count: shouldClearUnread ? 0 : c.unread_count,
              last_msg_preview: shouldAdvance ? trimmedPreview : c.last_msg_preview,
              last_msg_direction: shouldAdvance ? 'out' : c.last_msg_direction,
              last_msg_at: shouldAdvance
                ? formatShortLocalTime(enrichedMsg.sent_at)
                : c.last_msg_at,
              last_msg_sent_at:
                shouldAdvance && enrichedMsg.sent_at ? enrichedMsg.sent_at : c.last_msg_sent_at,
              unreplied_minutes: shouldAdvance ? 0 : c.unreplied_minutes,
              last_channel_mode: shouldAdvance
                ? ((enrichedMsg.share_mode || c.last_channel_mode) as ContactItem['last_channel_mode'])
                : c.last_channel_mode,
              last_channel_type: shouldAdvance
                ? ((enrichedMsg.channel_type || c.last_channel_type) as ContactItem['last_channel_type'])
                : c.last_channel_type,
            }),
            shouldAdvance
          );

          if (wasUnassigned) {
            void loadContacts();
            if (selectedIdRef.current === task.contactId) {
              void loadTimeline(task.contactId, false);
            }
          }
        } catch (err: any) {
          const reason =
            err?.message ||
            (task.file ? '附件发送失败或已被风控阻断' : '发送失败，请重试');
          toast.error(reason);

          const isShieldBlocked =
            err?.code === 'SHIELD_BLOCKED' || String(reason).includes('Sealo Shield');

          if (isShieldBlocked) {
            if (user?.role === 'admin') {
              try {
                if (selectedIdRef.current === task.contactId) {
                  await loadTimeline(task.contactId, false);
                }
              } finally {
                updateOptimisticOutbounds((prev) =>
                  prev.filter((item) => item.tempId !== task.tempId)
                );
                if (task.localBlobUrl) {
                  scheduleRevokeBlobUrl(task.localBlobUrl, 0);
                }
              }
            } else {
              updateOptimisticOutbounds((prev) =>
                prev.map((item) =>
                  item.tempId === task.tempId
                    ? { ...item, status: 'blocked', errorReason: reason }
                    : item
                )
              );
            }
          } else {
            updateOptimisticOutbounds((prev) =>
              prev.map((item) =>
                item.tempId === task.tempId
                  ? { ...item, status: 'failed', errorReason: reason }
                  : item
              )
            );
          }
          const failOptEntry = optimisticSummaryBackupRef.current.get(task.contactId);
          if (failOptEntry) {
            failOptEntry.tempIds.delete(task.tempId);
            if (failOptEntry.tempIds.size === 0) {
              optimisticSummaryBackupRef.current.delete(task.contactId);
              const snap = failOptEntry.backup;
              setContacts((prev) =>
                prev.map((c) =>
                  c.id === task.contactId
                    ? {
                        ...c,
                        last_msg_preview: snap.last_msg_preview,
                        last_msg_direction: snap.last_msg_direction,
                        last_msg_at: snap.last_msg_at,
                        last_msg_sent_at: snap.last_msg_sent_at,
                        unreplied_minutes: snap.unreplied_minutes,
                        last_channel_mode: snap.last_channel_mode,
                        last_channel_type: snap.last_channel_type,
                      }
                    : c
                )
              );
            }
          }
          void loadContacts();
        }
      }
    } finally {
      outboundWorkerBusyRef.current = false;
    }
  };

  const commitEnqueueOutboundSend = (snap: OutboundSendSnapshot) => {
    if (!snap.contactId || !snap.channelId) return;
    if (!snap.file && !snap.contentToSend.trim()) return;

    const contactId = snap.contactId;
    const fileSnapshot = snap.file;
    const localBlobUrl = fileSnapshot ? URL.createObjectURL(fileSnapshot) : '';
    const msgType: 'text' | AttachmentMediaKind = fileSnapshot
      ? classifyClientFile(fileSnapshot)
      : 'text';
    const quotedSnapshot = snap.quotedSnapshot ? { ...snap.quotedSnapshot } : null;
    const quotePreview = quotedSnapshot?.text ? quotedSnapshot.text.slice(0, 280) : '';
    const now = new Date();
    const nowIso = now.toISOString();
    const nowTimeShort = `${String(now.getHours()).padStart(2, '0')}:${String(
      now.getMinutes()
    ).padStart(2, '0')}`;

    const tempId = nextTempIdRef.current--;
    const enqueuedEpoch = ++syncEpochRef.current;
    const item: OptimisticOutboundItem = {
      tempId,
      clientKey: `opt-msg-${Math.abs(tempId)}`,
      contactId,
      channelId: snap.channelId,
      channelName: snap.channelName,
      channelType: snap.channelType,
      shareMode: snap.shareMode,
      senderUserId: user?.id,
      senderName: user?.display_name || user?.username || '我',
      contentToSend: snap.contentToSend.trim(),
      rawDraft: snap.rawDraft,
      origNote: snap.origNote,
      autoTrans: snap.autoTrans,
      targetLang: snap.targetLang,
      quotedSnapshot,
      quotePreview,
      file: fileSnapshot,
      localBlobUrl,
      msgType,
      sentAt: nowIso,
      enqueuedEpoch,
      status: 'sending',
    };

    // Synchronously clear composer & staged attachment so the next message can be typed immediately
    setDraftForContact(contactId, '');
    if (selectedIdRef.current === contactId) {
      invalidatePreviewTranslation();
      setQuotedMsg(null);
      if (fileSnapshot && stagedFileRef.current === fileSnapshot) {
        clearStagedFile();
      }
    }

    forceScrollBottomRef.current = true;
    updateOptimisticOutbounds((prev) => [...prev, item]);

    const rawPreviewText =
      msgType === 'image'
        ? item.contentToSend
          ? `[图片] ${item.contentToSend}`
          : `[图片] ${fileSnapshot?.name || '图片'}`
        : msgType === 'video'
        ? item.contentToSend
          ? `[视频] ${fileSnapshot?.name || '视频'} · ${item.contentToSend}`
          : `[视频] ${fileSnapshot?.name || '视频'}`
        : msgType === 'audio'
        ? item.contentToSend
          ? `[音频] ${fileSnapshot?.name || '音频'} · ${item.contentToSend}`
          : `[音频] ${fileSnapshot?.name || '音频'}`
        : msgType === 'document'
        ? item.contentToSend
          ? `[文件] ${fileSnapshot?.name || '附件'} · ${item.contentToSend}`
          : `[文件] ${fileSnapshot?.name || '附件'}`
        : item.contentToSend;
    const optimisticPreview =
      rawPreviewText.length > 80 ? `${rawPreviewText.slice(0, 80)}...` : rawPreviewText;

    if (autoSelectedContactIdRef.current === contactId) {
      autoSelectedContactIdRef.current = null;
    }
    if (
      quickScope === 'unread' &&
      (contactsRef.current.find((c) => c.id === contactId)?.unread_count || 0) > 0
    ) {
      setUnreadScopeRetainedId(contactId);
    }

    lastContactReadEpochRef.current.set(contactId, enqueuedEpoch);
    lastUnreadMutationEpochRef.current.set(contactId, enqueuedEpoch);

    const existingOpt = optimisticSummaryBackupRef.current.get(contactId);
    if (existingOpt) {
      existingOpt.tempIds.add(tempId);
    } else {
      const curContact = contactsRef.current.find((c) => c.id === contactId);
      if (curContact) {
        optimisticSummaryBackupRef.current.set(contactId, {
          tempIds: new Set([tempId]),
          backup: {
            last_msg_preview: curContact.last_msg_preview,
            last_msg_direction: curContact.last_msg_direction,
            last_msg_at: curContact.last_msg_at,
            last_msg_sent_at: curContact.last_msg_sent_at,
            unreplied_minutes: curContact.unreplied_minutes,
            last_channel_mode: curContact.last_channel_mode,
            last_channel_type: curContact.last_channel_type,
          },
        });
      }
    }

    setContacts((prev) =>
      prev.map((c) =>
        c.id === contactId
          ? {
              ...c,
              unread_count: 0,
              last_msg_preview: optimisticPreview,
              last_msg_direction: 'out',
              unreplied_minutes: 0,
              last_msg_at: nowTimeShort,
            }
          : c
      )
    );

    outboundQueueRef.current.push(item);
    void pumpOutboundQueue();
    if (selectedIdRef.current === contactId) {
      window.requestAnimationFrame(() => composerTextareaRef.current?.focus());
    }
  };

  const enqueueOutboundSend = (
    contentToSend: string,
    rawDraft: string,
    origNote: string,
    autoTrans: boolean
  ) => {
    if (!syncedActiveContact || !selectedChannelId || !selectedChannelObj) return;
    const fileSnapshot = stagedFileRef.current;
    if (!fileSnapshot && !contentToSend.trim()) return;

    const snap: OutboundSendSnapshot = {
      contactId: syncedActiveContact.id,
      channelId: selectedChannelObj.id,
      channelName: selectedChannelObj.name || `通道 #${selectedChannelObj.id}`,
      channelType: selectedChannelObj.channel_type || 'personal_qr',
      shareMode: selectedChannelObj.share_mode || 'shared_main',
      targetLang: targetLangRef.current,
      contentToSend: contentToSend.trim(),
      rawDraft,
      origNote,
      autoTrans,
      file: fileSnapshot,
      quotedSnapshot: quotedMsg ? { ...quotedMsg } : null,
    };

    if (!syncedActiveContact.is_group && isColdQrChannel(selectedChannelObj)) {
      setPendingColdSend({
        ...snap,
        contactName:
          syncedActiveContact.display_name ||
          syncedActiveContact.primary_phone ||
          `客户 #${syncedActiveContact.id}`,
        contactPhone: syncedActiveContact.primary_phone || '',
        channelPhone: selectedChannelObj.phone || '',
        fileName: fileSnapshot?.name || '',
      });
      return;
    }

    commitEnqueueOutboundSend(snap);
  };

  const handleRetryOptimisticMsg = (tempId: number) => {
    const target = optimisticOutboundsRef.current.find((it) => it.tempId === tempId);
    if (!target || target.status !== 'failed') return;
    const retryEpoch = ++syncEpochRef.current;
    lastContactReadEpochRef.current.set(target.contactId, retryEpoch);
    lastUnreadMutationEpochRef.current.set(target.contactId, retryEpoch);
    const existingOpt = optimisticSummaryBackupRef.current.get(target.contactId);
    if (existingOpt) {
      existingOpt.tempIds.add(tempId);
    } else {
      const curContact = contactsRef.current.find((c) => c.id === target.contactId);
      if (curContact) {
        optimisticSummaryBackupRef.current.set(target.contactId, {
          tempIds: new Set([tempId]),
          backup: {
            last_msg_preview: curContact.last_msg_preview,
            last_msg_direction: curContact.last_msg_direction,
            last_msg_at: curContact.last_msg_at,
            last_msg_sent_at: curContact.last_msg_sent_at,
            unreplied_minutes: curContact.unreplied_minutes,
            last_channel_mode: curContact.last_channel_mode,
            last_channel_type: curContact.last_channel_type,
          },
        });
      }
    }
    const retried: OptimisticOutboundItem = {
      ...target,
      status: 'sending',
      errorReason: undefined,
      sentAt: new Date().toISOString(),
      enqueuedEpoch: retryEpoch,
    };
    forceScrollBottomRef.current = true;
    updateOptimisticOutbounds((prev) =>
      prev.map((it) => (it.tempId === tempId ? retried : it))
    );
    outboundQueueRef.current.push(retried);
    void pumpOutboundQueue();
  };

  const handleReEditOptimisticMsg = (tempId: number) => {
    const target = optimisticOutboundsRef.current.find((it) => it.tempId === tempId);
    if (!target) return;
    updateOptimisticOutbounds((prev) => prev.filter((it) => it.tempId !== tempId));
    if (target.localBlobUrl) {
      scheduleRevokeBlobUrl(target.localBlobUrl, 0);
    }
    if (target.rawDraft.trim()) {
      setDraftForContact(target.contactId, (prev) =>
        prev.trim() ? `${prev}\n${target.rawDraft}` : target.rawDraft
      );
    }
    if (selectedIdRef.current === target.contactId) {
      setComposerMode('reply');
      invalidatePreviewTranslation();
      if (!quotedMsg && target.quotedSnapshot) {
        setQuotedMsg(target.quotedSnapshot);
      }
      if (!stagedFileRef.current && target.file) {
        stageNewFile(target.file);
      }
      window.requestAnimationFrame(() => composerTextareaRef.current?.focus());
    }
  };

  const handleDismissOptimisticMsg = (tempId: number) => {
    const target = optimisticOutboundsRef.current.find((it) => it.tempId === tempId);
    updateOptimisticOutbounds((prev) => prev.filter((it) => it.tempId !== tempId));
    if (target?.localBlobUrl) {
      scheduleRevokeBlobUrl(target.localBlobUrl, 0);
    }
  };

  const insertEmojiIntoComposer = (emoji: string) => {
    if (!syncedActiveContact) return;
    const targetContactId = syncedActiveContact.id;
    const el = composerTextareaRef.current;
    const isReplyMode = composerMode === 'reply';
    const currentText = isReplyMode
      ? draftByContactRef.current[targetContactId] ?? ''
      : whisperDraftByContactRef.current[targetContactId] ?? '';
    const start =
      el && typeof el.selectionStart === 'number' ? el.selectionStart : currentText.length;
    const end = el && typeof el.selectionEnd === 'number' ? el.selectionEnd : start;
    const nextText = `${currentText.slice(0, start)}${emoji}${currentText.slice(end)}`;
    if (isReplyMode) {
      setDraftForContact(targetContactId, nextText);
      invalidatePreviewTranslation();
    } else {
      setWhisperDraftForContact(targetContactId, nextText);
    }
    const nextCaret = start + emoji.length;
    window.requestAnimationFrame(() => {
      const target = composerTextareaRef.current;
      if (target) {
        target.focus();
        target.setSelectionRange(nextCaret, nextCaret);
      }
    });
  };

  const handleToggleMessageReaction = async (m: TimelineMessage, clickedEmoji: string) => {
    if (!syncedActiveContact || m.id <= 0) return;
    const targetContactId = syncedActiveContact.id;
    const prevReactions = m.reactions;
    const existingSelf = (prevReactions || []).find((r) => r.actor_key === 'self' || r.from_me);
    const nextEmoji = existingSelf?.emoji === clickedEmoji ? '' : clickedEmoji;

    const optimisticReactions: MessageReactionItem[] = (prevReactions || []).filter(
      (r) => r.actor_key !== 'self' && !r.from_me
    );
    if (nextEmoji) {
      optimisticReactions.push({
        actor_key: 'self',
        actor_name: user?.display_name || user?.username || '我',
        from_me: true,
        user_id: user?.id,
        emoji: nextEmoji,
        updated_at: Math.floor(Date.now() / 1000),
      });
    }

    setReactionPickerMsgId(null);
    setMessages((prev) =>
      prev.map((item) => (item.id === m.id ? { ...item, reactions: optimisticReactions } : item))
    );

    try {
      const res = await apiFetch<{ message_id: number; reactions: MessageReactionItem[] }>(
        `/api/v1/contacts/${targetContactId}/messages/${m.id}/react`,
        {
          method: 'POST',
          body: JSON.stringify({ emoji: nextEmoji }),
        }
      );
      if (
        selectedIdRef.current === targetContactId &&
        activeContactRef.current?.id === targetContactId
      ) {
        setMessages((prev) =>
          prev.map((item) =>
            item.id === m.id ? { ...item, reactions: res.reactions || [] } : item
          )
        );
      }
    } catch (err: any) {
      if (
        selectedIdRef.current === targetContactId &&
        activeContactRef.current?.id === targetContactId
      ) {
        setMessages((prev) =>
          prev.map((item) => (item.id === m.id ? { ...item, reactions: prevReactions } : item))
        );
      }
      toast.error(err?.message || '发送表情回应失败');
    }
  };

  const triggerPrimarySend = async () => {
    if (pendingColdSend || !syncedActiveContact) return;
    if (composerMode === 'manual' || composerMode === 'whisper') {
      enqueueWhisperSend(composerMode);
      return;
    }
    if (blockedByReach) {
      toast.error(unreachableReason);
      return;
    }
    if (selectedWindowStatus.blockedByWindow) {
      toast.error('官方 Cloud API 当前超出 24 小时免费窗口，请点击下方按钮切换至扫码通道或私号发送');
      return;
    }
    const targetContactId = syncedActiveContact.id;
    const currentDraftTrimmed = (draftByContactRef.current[targetContactId] ?? '').trim();
    const currentStagedFile = stagedFileRef.current;
    if (!currentStagedFile && !currentDraftTrimmed) return;
    if (!selectedChannelId) {
      toast.error('请先选择可用的发送通道');
      return;
    }
    if (currentStagedFile && !currentDraftTrimmed) {
      enqueueOutboundSend('', '', '', false);
      return;
    }
    if (isRawSend || !hasTranslatableLetters(currentDraftTrimmed)) {
      enqueueOutboundSend(currentDraftTrimmed, currentDraftTrimmed, '', false);
      return;
    }
    if (translateMode === 'preview') {
      const meta = previewMetaRef.current;
      const previewMatchesCurrent =
        Boolean(previewTranslated.trim()) &&
        meta !== null &&
        meta.contactId === targetContactId &&
        meta.sourceDraft === currentDraftTrimmed &&
        meta.targetLang === targetLangRef.current;
      if (previewMatchesCurrent) {
        enqueueOutboundSend(
          previewTranslated.trim(),
          currentDraftTrimmed,
          currentDraftTrimmed,
          false
        );
      } else {
        if (previewTranslated) invalidatePreviewTranslation();
        if (translating) return;
        await handlePreviewTranslate();
      }
    } else {
      enqueueOutboundSend(currentDraftTrimmed, currentDraftTrimmed, '', true);
    }
  };

  const handleComposerSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    await triggerPrimarySend();
  };

  const handleTextareaKeyDown = (e: React.KeyboardEvent<HTMLTextAreaElement>) => {
    if (e.nativeEvent.isComposing || e.keyCode === 229) return;
    if (e.key === 'Enter' && !e.shiftKey) {
      e.preventDefault();
      triggerPrimarySend();
    }
  };

  const handleTextareaPaste = (e: React.ClipboardEvent<HTMLTextAreaElement>) => {
    if (composerMode !== 'reply' || composerBlocked) return;
    const items = e.clipboardData?.items;
    if (!items) return;
    for (let i = 0; i < items.length; i++) {
      const item = items[i];
      if (item.kind === 'file') {
        const file = item.getAsFile();
        if (file) {
          e.preventDefault();
          const hasMeaningfulName = Boolean(
            file.name && file.name !== 'image.png' && file.name !== 'blob'
          );
          let staged = file;
          if (!hasMeaningfulName && file.type.startsWith('image/')) {
            const ext = (file.type.split('/')[1] || 'png').replace(/[^a-z0-9]/gi, '') || 'png';
            const stamp = new Date().toTimeString().slice(0, 8).replace(/:/g, '');
            staged = new File([file], `screenshot_${stamp}.${ext}`, { type: file.type });
            toast.info('已粘贴剪贴板截图，确认后即可发送');
          } else {
            toast.info(`已粘贴附件：${staged.name}`);
          }
          stageNewFile(staged);
          return;
        }
      }
    }
  };

  const handleDropOnChat = (e: React.DragEvent<HTMLDivElement>) => {
    e.preventDefault();
    dragDepthRef.current = 0;
    setIsDraggingFile(false);
    if (!syncedActiveContact?.owner_user_id || composerMode !== 'reply' || composerBlocked) {
      return;
    }
    const file = e.dataTransfer?.files?.[0];
    if (file) {
      stageNewFile(file);
    }
  };

  const handleTransfer = async (targetUserId: number) => {
    if (!syncedActiveContact || !targetUserId) return;
    const targetId = syncedActiveContact.id;
    try {
      const res = await apiFetch<{ message: string }>(
        `/api/v1/contacts/${targetId}/transfer`,
        {
          method: 'POST',
          body: JSON.stringify({ target_user_id: targetUserId }),
        }
      );
      toast.success(res.message || '客户负责人已更新');
      await Promise.all([loadTimeline(targetId, false), loadContacts()]);
    } catch (err: any) {
      toast.error(err.message);
    }
  };

  const handleStageChange = async (stage: string) => {
    setHeaderStageMenuOpen(false);
    if (!syncedActiveContact || syncedActiveContact.stage === stage) return;
    const targetId = syncedActiveContact.id;
    const prevStage = syncedActiveContact.stage;
    const meta = resolveStageMeta(stage, stageDict);
    setActiveContact((prev) => (prev && prev.id === targetId ? { ...prev, stage } : prev));
    setContacts((prev) =>
      prev.map((c) => (c.id === targetId ? { ...c, stage } : c))
    );
    try {
      await apiFetch(`/api/v1/contacts/${targetId}`, {
        method: 'PATCH',
        body: JSON.stringify({ stage }),
      });
      if (meta.category === 'lost') {
        toast.info(`跟进阶段已切至「${meta.label}」，客户已归入左侧「待培育池」`);
      } else {
        toast.info(`跟进阶段已更新为「${meta.label}」`);
      }
      await Promise.all([loadInboxTree(), loadTimeline(targetId, false)]);
    } catch (err: any) {
      setActiveContact((prev) =>
        prev && prev.id === targetId ? { ...prev, stage: prevStage } : prev
      );
      await loadContacts();
      toast.error(err.message || '切换跟进阶段失败');
    }
  };

  const copyText = (txt: string, label = '内容') => {
    navigator.clipboard?.writeText(txt);
    toast.success(`已复制${label}`);
  };

  // Fill personal onboarding snippet into composer
  const handleFillPrivateIntroSnippet = () => {
    if (!syncedActiveContact?.owner_user_id) {
      toast.info('请先点击「接入会话」锁定归属后再填入引流话术');
      return;
    }
    const targetContactId = syncedActiveContact.id;
    const ownPriv = sendableChannels.find((ch) => ch.share_mode === 'bound_private');
    const phoneHint = ownPriv?.phone ? `（${ownPriv.phone}）` : '';
    const intro = `您好！为了更方便地给您发送高清产品图与方案资料，请添加我本人的企业专属 WhatsApp 工作号${phoneHint}，后续由我一对一为您提供即时服务。`;
    setComposerMode('reply');
    setDraftForContact(targetContactId, intro);
    invalidatePreviewTranslation();
    toast.info('已填入个人号引流话术，可按需微调后发送');
    window.setTimeout(() => composerTextareaRef.current?.focus(), 40);
  };

  // Apply or save custom view
  const handleApplyCustomView = (cv: SavedCustomView) => {
    setActiveCustomViewId(cv.id);
    setOwnerFilter('all');
    setQuickScope(cv.quickScope);
    setStageFilterKey(cv.stageFilterKey);
    setTagFilterLabel(cv.tagFilterLabel ?? null);
    setFilterUnlinkedOnly(cv.filterUnlinkedOnly);
    setFilterSharedMainOnly(cv.filterSharedMainOnly);
    setFilterTimeoutOnly(cv.filterTimeoutOnly);
    toast.info(`已应用视图「${cv.name}」`);
  };

  const handleSaveCustomView = () => {
    const name = saveViewName.trim();
    if (!name) {
      toast.error('请输入自定义视图名称');
      return;
    }
    const created: SavedCustomView = {
      id: `cv_${Date.now()}`,
      name,
      icon: '⭐',
      quickScope,
      stageFilterKey,
      tagFilterLabel,
      filterUnlinkedOnly,
      filterSharedMainOnly,
      filterTimeoutOnly,
    };
    persistCustomViews([...customViews, created]);
    setActiveCustomViewId(created.id);
    setSaveViewName('');
    setSaveViewFormOpen(false);
    toast.success(`已保存视图「${name}」`);
  };

  const handleDeleteCustomView = (id: string) => {
    const next = customViews.filter((v) => v.id !== id);
    persistCustomViews(next);
    if (activeCustomViewId === id) {
      setActiveCustomViewId(null);
    }
  };

  const handleResetAllViews = () => {
    setActiveCustomViewId(null);
    setOwnerFilter('all');
    setChatTypeFilter('all');
    setQuickScope('all');
    setStageFilterKey(null);
    setTagFilterLabel(null);
    setFilterUnlinkedOnly(false);
    setFilterSharedMainOnly(false);
    setFilterTimeoutOnly(false);
  };

  const canManageActivePool = Boolean(
    activeContact &&
      (user?.role === 'admin' ||
        !activeContact.owner_user_id ||
        activeContact.owner_user_id === user?.id)
  );

  const canManageGroupCollabs = Boolean(
    activeContact?.is_group &&
      (user?.role === 'admin' ||
        (Boolean(activeContact.owner_user_id) && activeContact.owner_user_id === user?.id))
  );

  const activeOwnerName = useMemo(() => {
    if (!activeContact?.owner_user_id) return '';
    return (
      activeContact.owner_name?.trim() ||
      contacts.find((c) => c.id === activeContact.id)?.owner_name?.trim() ||
      teamUsers.find((u) => u.id === activeContact.owner_user_id)?.display_name?.trim() ||
      treeData?.seats.find((s) => s.user_id === activeContact.owner_user_id)?.display_name?.trim() ||
      '已分配'
    );
  }, [activeContact, contacts, teamUsers, treeData?.seats]);

  const handleSaveGroupCollaborators = async (nextIds: number[]) => {
    if (!activeContact?.is_group || collabSaving) return;
    setCollabSaving(true);
    try {
      const res = await apiFetch<{
        contact_id: number;
        owner_user_id?: number;
        collaborators: GroupCollaboratorBrief[];
        collaborator_user_ids: number[];
        private_joined_user_ids: number[];
        participant_user_ids: number[];
        message: string;
      }>(`/api/v1/contacts/${activeContact.id}/collaborators`, {
        method: 'PUT',
        body: JSON.stringify({ collaborator_user_ids: nextIds }),
      });
      setGroupCollaborators(res.collaborators || []);
      setGroupCollabUserIds(res.collaborator_user_ids || []);
      setGroupPrivJoinedIds(res.private_joined_user_ids || []);
      setGroupParticipantIds(res.participant_user_ids || []);
      toast.success(res.message || '群协作成员已更新');
      await Promise.all([loadTimeline(activeContact.id, false), loadContacts()]);
    } catch (err: any) {
      toast.error(err.message || '更新群协作成员失败');
    } finally {
      setCollabSaving(false);
    }
  };

  const activePoolInfo = useMemo(() => {
    if (!activeContact) return null;
    return classifyContactPools(activeContact);
  }, [activeContact]);

  // Scope counts within currently selected owner/pool slice
  const ownerScopedContacts = useMemo(() => {
    return contacts.filter((c) => {
      const cls = classifyContactPools(c);
      if (ownerFilter === 'mine') {
        return isUserContactParticipant(c, user?.id) && !cls.isNoiseReduced;
      }
      if (ownerFilter === 'ai_takeover') return Boolean(c.ai_takeover);
      if (ownerFilter === 'pool_unassigned') return cls.isUnassignedPool;
      if (ownerFilter === 'pool_key') return cls.isKey;
      if (ownerFilter === 'pool_valid') return cls.isValid;
      if (ownerFilter === 'pool_nurture') return cls.isNurture;
      if (ownerFilter === 'pool_invalid') return cls.isInvalid;
      if (typeof ownerFilter === 'number') return isUserContactParticipant(c, ownerFilter);
      return true;
    });
  }, [contacts, ownerFilter, user?.id]);

  const directChatCount = useMemo(
    () => ownerScopedContacts.filter((c) => !c.is_group).length,
    [ownerScopedContacts]
  );
  const groupChatCount = useMemo(
    () => ownerScopedContacts.filter((c) => Boolean(c.is_group)).length,
    [ownerScopedContacts]
  );
  const unreadCount = useMemo(
    () => ownerScopedContacts.filter((c) => (c.unread_count || 0) > 0).length,
    [ownerScopedContacts]
  );
  const unrepliedCount = useMemo(
    () => ownerScopedContacts.filter((c) => c.last_msg_direction === 'in').length,
    [ownerScopedContacts]
  );
  const validCount = useMemo(
    () =>
      ownerScopedContacts.filter((c) => {
        const q = normalizeQual(c.qual_status);
        return q === 'key' || q === 'valid';
      }).length,
    [ownerScopedContacts]
  );

  const stageCountMap = useMemo(() => {
    const counts: Record<string, number> = {};
    for (const c of ownerScopedContacts) {
      if (!c.is_crm_archived) continue;
      const k = resolveStageMeta(c.stage, stageDict).key;
      counts[k] = (counts[k] || 0) + 1;
    }
    return counts;
  }, [ownerScopedContacts, stageDict]);

  const tagCountMap = useMemo(() => {
    const counts: Record<string, number> = {};
    for (const c of ownerScopedContacts) {
      for (const t of c.tags || []) {
        counts[t] = (counts[t] || 0) + 1;
      }
    }
    return counts;
  }, [ownerScopedContacts]);

  const filterTagOptions = useMemo(() => {
    const seen = new Set<string>();
    const list: { label: string; color?: DictColor }[] = [];
    for (const tg of tagDict) {
      if (!seen.has(tg.label)) {
        seen.add(tg.label);
        list.push({ label: tg.label, color: tg.color });
      }
    }
    for (const label of Object.keys(tagCountMap)) {
      if (!seen.has(label)) {
        seen.add(label);
        list.push({ label });
      }
    }
    return list;
  }, [tagDict, tagCountMap]);

  const activeFilterCount =
    (stageFilterKey ? 1 : 0) +
    (tagFilterLabel ? 1 : 0) +
    (filterUnlinkedOnly ? 1 : 0) +
    (filterSharedMainOnly ? 1 : 0) +
    (filterTimeoutOnly ? 1 : 0);

  const filteredContacts = useMemo(() => {
    return ownerScopedContacts.filter((c) => {
      const q = search.trim().toLowerCase();
      const zhCountry = formatCountryNameZh(c.country_code).toLowerCase();
      const stageMeta = resolveStageMeta(c.stage, stageDict);
      const qual = normalizeQual(c.qual_status);
      const matchQuery =
        !q ||
        c.display_name.toLowerCase().includes(q) ||
        c.primary_phone.includes(q) ||
        (c.group_jid || '').toLowerCase().includes(q) ||
        (c.group_topic || '').toLowerCase().includes(q) ||
        (c.email || '').toLowerCase().includes(q) ||
        (c.country_code || '').toLowerCase().includes(q) ||
        zhCountry.includes(q) ||
        (Boolean(c.is_crm_archived) && stageMeta.label.toLowerCase().includes(q)) ||
        (c.notes || '').toLowerCase().includes(q) ||
        (c.owner_name || '').toLowerCase().includes(q) ||
        (c.collaborators || []).some((cl) => cl.display_name.toLowerCase().includes(q)) ||
        (c.tags || []).some((t) => t.toLowerCase().includes(q));
      if (!matchQuery) return false;
      if (chatTypeFilter === 'group' && !c.is_group) return false;
      if (chatTypeFilter === 'direct' && c.is_group) return false;
      if (
        quickScope === 'unread' &&
        c.unread_count <= 0 &&
        !(c.id === selectedId && c.id === unreadScopeRetainedId)
      ) {
        return false;
      }
      if (quickScope === 'unreplied' && c.last_msg_direction !== 'in') return false;
      if (quickScope === 'valid' && qual !== 'key' && qual !== 'valid') return false;
      if (stageFilterKey && (!c.is_crm_archived || stageMeta.key !== stageFilterKey)) return false;
      if (tagFilterLabel && !(c.tags || []).includes(tagFilterLabel)) return false;
      if (filterUnlinkedOnly && c.has_private_channel) return false;
      if (filterSharedMainOnly && !c.has_shared_main && !c.has_waba_api) return false;
      if (filterTimeoutOnly && !(c.last_msg_direction === 'in' && (c.unreplied_minutes || 0) >= 15)) {
        return false;
      }
      return true;
    });
  }, [
    ownerScopedContacts,
    search,
    stageDict,
    chatTypeFilter,
    quickScope,
    selectedId,
    unreadScopeRetainedId,
    stageFilterKey,
    tagFilterLabel,
    filterUnlinkedOnly,
    filterSharedMainOnly,
    filterTimeoutOnly,
  ]);

  const queueHeadingLabel = useMemo(() => {
    if (activeCustomViewId) {
      const cv = customViews.find((v) => v.id === activeCustomViewId);
      if (cv) return cv.name;
    }
    if (ownerFilter === 'all') return '全部会话';
    if (ownerFilter === 'mine') return '我的会话';
    if (ownerFilter === 'ai_takeover') return 'AI 托管中';
    if (ownerFilter === 'pool_unassigned') return '待分配公海';
    if (ownerFilter === 'pool_key') return '重点客户池';
    if (ownerFilter === 'pool_valid') return '有效跟进池';
    if (ownerFilter === 'pool_nurture') return '待培育池';
    if (ownerFilter === 'pool_invalid') return '无效线索池';
    const seat = treeData?.seats.find((s) => s.user_id === ownerFilter);
    return seat ? seat.display_name : '指定坐席';
  }, [ownerFilter, treeData, activeCustomViewId, customViews]);

  const hasResettableScope =
    Boolean(activeCustomViewId) ||
    ownerFilter !== 'all' ||
    chatTypeFilter !== 'all' ||
    activeFilterCount > 0;

  const renderAckIcon = (ack: string) => {
    if (ack === 'read') {
      return (
        <span title="客户已读" className="inline-flex">
          <CheckCheck className="w-3.5 h-3.5 text-[#2563EB] dark:text-[#60A5FA]" />
        </span>
      );
    }
    if (ack === 'delivered') {
      return (
        <span title="已送达" className="inline-flex">
          <CheckCheck className="w-3.5 h-3.5 text-[#64748B]" />
        </span>
      );
    }
    return (
      <span title="已发出" className="inline-flex">
        <Check className="w-3.5 h-3.5 text-[#94A3B8]" />
      </span>
    );
  };

  const renderDocumentCard = (authUrl: string, fileTitle: string, extraCaption: string) => {
    const extLabel = (fileTitle.split('.').pop() || 'FILE').toUpperCase().slice(0, 5);
    return (
      <div className="space-y-2">
        <a
          href={authUrl}
          target="_blank"
          rel="noreferrer"
          className="flex items-center justify-between gap-3 p-2.5 rounded-xl bg-white/90 dark:bg-[#0E1626] border border-[#CBD5E1]/80 dark:border-[#2A3B59] hover:border-[#2563EB] transition-colors min-w-[230px] max-w-[340px]"
        >
          <div className="flex items-center gap-2.5 min-w-0">
            <div className="w-9 h-9 rounded-lg bg-[#EFF6FF] dark:bg-[#1E3A8A]/45 text-[#2563EB] dark:text-[#60A5FA] flex items-center justify-center shrink-0">
              <FileText className="w-4 h-4" />
            </div>
            <div className="min-w-0">
              <div className="text-[13px] font-semibold text-[#0F172A] dark:text-white truncate">
                {fileTitle}
              </div>
              <div className="text-xs font-mono text-[#64748B] dark:text-[#94A3B8]">
                {extLabel} 附件 · 点击预览或下载
              </div>
            </div>
          </div>
          <Download className="w-4 h-4 text-[#64748B] shrink-0" />
        </a>
        {extraCaption && (
          <p className="text-[14px] leading-relaxed whitespace-pre-wrap break-words">
            {extraCaption}
          </p>
        )}
      </div>
    );
  };

  const renderMediaAttachment = (m: TimelineMessage) => {
    if (!m.media_url) return null;
    const authUrl = buildMediaURL(m.media_url);

    if (m.msg_type === 'image') {
      const cleanCap = m.content === '[图片]' || m.content === '[图片消息]' ? '' : m.content;
      return (
        <div className="space-y-2">
          <div
            onClick={() => setLightboxUrl(authUrl)}
            className="relative group/img cursor-zoom-in rounded-xl overflow-hidden border border-black/[0.06] dark:border-white/[0.08] bg-black/[0.03] max-w-[320px]"
          >
            <img
              src={authUrl}
              alt="聊天图片"
              loading="lazy"
              onLoad={handleTimelineImageLoad}
              className="max-h-64 w-auto object-contain block"
            />
            <div className="absolute inset-0 bg-slate-900/0 group-hover/img:bg-slate-900/20 transition-colors flex items-center justify-center">
              <span className="opacity-0 group-hover/img:opacity-100 transition-opacity px-2.5 py-1 rounded-full bg-slate-900/75 text-white text-xs inline-flex items-center gap-1">
                <ZoomIn className="w-3 h-3" />
                点击放大
              </span>
            </div>
          </div>
          {cleanCap && (
            <p className="text-[14px] leading-relaxed whitespace-pre-wrap break-words">{cleanCap}</p>
          )}
        </div>
      );
    }

    if (m.msg_type === 'video') {
      const lines = (m.content || '').split('\n');
      const firstLine = (lines[0] || '').trim();
      const isPlaceholder = firstLine === '' || firstLine === '[视频]' || firstLine === '[视频消息]';
      const hasFilename = lines.length > 1 || /\.[a-z0-9]{1,12}$/i.test(firstLine);
      const fileTitle = isPlaceholder ? '视频附件' : hasFilename ? firstLine : '视频附件';
      const extraCaption = isPlaceholder
        ? lines.slice(1).join('\n').trim()
        : hasFilename
        ? lines.slice(1).join('\n').trim()
        : firstLine;

      if (mediaLoadFailedIds[m.id]) {
        return renderDocumentCard(authUrl, fileTitle, extraCaption);
      }

      return (
        <div className="space-y-2">
          <div className="rounded-xl overflow-hidden border border-black/[0.08] dark:border-white/[0.1] bg-slate-950 max-w-[340px]">
            <video
              src={authUrl}
              controls
              playsInline
              preload="metadata"
              onLoadedData={handleTimelineImageLoad}
              onError={() => setMediaLoadFailedIds((p) => ({ ...p, [m.id]: true }))}
              className="max-h-72 w-full block"
            />
            <div className="px-2.5 py-1.5 bg-white/95 dark:bg-[#0E1626] border-t border-black/[0.06] dark:border-white/[0.08] flex items-center justify-between gap-2 text-xs text-[#475569] dark:text-[#94A3B8]">
              <span className="inline-flex items-center gap-1.5 min-w-0 truncate">
                <Film className="w-3.5 h-3.5 text-[#2563EB] dark:text-[#60A5FA] shrink-0" />
                <span className="truncate">{fileTitle}</span>
              </span>
              <a
                href={authUrl}
                download={fileTitle}
                target="_blank"
                rel="noreferrer"
                className="inline-flex items-center gap-1 text-[#2563EB] dark:text-[#60A5FA] hover:underline shrink-0"
              >
                <Download className="w-3 h-3" />
                <span>下载</span>
              </a>
            </div>
          </div>
          {extraCaption && (
            <p className="text-[14px] leading-relaxed whitespace-pre-wrap break-words">
              {extraCaption}
            </p>
          )}
        </div>
      );
    }

    if (m.msg_type === 'audio') {
      const lines = (m.content || '').split('\n');
      const firstLine = (lines[0] || '').trim();
      const isPlaceholder = firstLine === '' || firstLine === '[语音消息]' || firstLine === '[音频]';
      const fileTitle = isPlaceholder ? '语音 / 音频消息' : firstLine;
      const extraCaption = lines.slice(1).join('\n').trim();

      if (mediaLoadFailedIds[m.id]) {
        return renderDocumentCard(authUrl, fileTitle, extraCaption);
      }

      return (
        <div className="space-y-2 min-w-[240px] max-w-[340px]">
          <div className="p-2.5 rounded-xl bg-white/90 dark:bg-[#0E1626] border border-[#CBD5E1]/80 dark:border-[#2A3B59] space-y-2">
            <div className="flex items-center justify-between gap-2">
              <div className="flex items-center gap-2 min-w-0">
                <div className="w-8 h-8 rounded-lg bg-[#EFF6FF] dark:bg-[#1E3A8A]/45 text-[#2563EB] dark:text-[#60A5FA] flex items-center justify-center shrink-0">
                  <Music className="w-4 h-4" />
                </div>
                <div className="text-[13px] font-semibold text-[#0F172A] dark:text-white truncate">
                  {fileTitle}
                </div>
              </div>
              <a
                href={authUrl}
                download={fileTitle}
                target="_blank"
                rel="noreferrer"
                className="p-1.5 rounded-lg text-[#64748B] hover:text-[#2563EB] hover:bg-[#EFF6FF] dark:hover:bg-[#1E3A8A]/40 transition-colors shrink-0"
                title="下载音频文件"
              >
                <Download className="w-4 h-4" />
              </a>
            </div>
            <audio
              src={authUrl}
              controls
              preload="metadata"
              onError={() => setMediaLoadFailedIds((p) => ({ ...p, [m.id]: true }))}
              className="w-full h-9 block"
            />
          </div>
          {extraCaption && (
            <p className="text-[14px] leading-relaxed whitespace-pre-wrap break-words">
              {extraCaption}
            </p>
          )}
        </div>
      );
    }

    if (m.msg_type === 'sticker') {
      if (mediaLoadFailedIds[m.id]) {
        return (
          <p className="text-[13.5px] leading-relaxed text-[#475569] dark:text-[#CBD5E1]">
            {m.content || '[贴纸表情]'}
          </p>
        );
      }
      return (
        <div
          onClick={() => setLightboxUrl(authUrl)}
          className="cursor-zoom-in inline-block select-none group/stk"
          title="点击查看大图"
        >
          <img
            src={authUrl}
            alt={m.content || '贴纸表情'}
            loading="lazy"
            onLoad={handleTimelineImageLoad}
            onError={() => setMediaLoadFailedIds((p) => ({ ...p, [m.id]: true }))}
            className="w-32 h-32 object-contain drop-shadow-sm transition-transform group-hover/stk:scale-[1.04]"
          />
        </div>
      );
    }

    if (m.msg_type === 'document') {
      const lines = (m.content || '').split('\n');
      const fileTitle = lines[0] || '附件文件';
      const extraCaption = lines.slice(1).join('\n').trim();
      return renderDocumentCard(authUrl, fileTitle, extraCaption);
    }

    return null;
  };

  const renderMessageTextWithFold = (msgId: number, text: string) => {
    const jumboCount = getJumboEmojiCount(text);
    if (jumboCount > 0) {
      const sizeCls =
        jumboCount === 1
          ? 'text-[38px] leading-[1.2]'
          : jumboCount === 2
          ? 'text-[30px] leading-[1.25]'
          : 'text-[25px] leading-[1.3]';
      return <p className={`${sizeCls} select-text tracking-wide py-0.5`}>{text.trim()}</p>;
    }
    const isLong = text.length > 420;
    const expanded = !!expandedMsgIds[msgId];
    const shown = isLong && !expanded ? `${text.slice(0, 420)}...` : text;

    return (
      <div className="space-y-1.5">
        <p className="text-[14px] leading-[1.65] whitespace-pre-wrap break-words">{shown}</p>
        {isLong && (
          <button
            type="button"
            onClick={() => setExpandedMsgIds((p) => ({ ...p, [msgId]: !expanded }))}
            className="inline-flex items-center gap-1 text-xs font-semibold text-[#2563EB] dark:text-[#60A5FA] hover:underline"
          >
            {expanded ? (
              <>
                <span>收起长文</span>
                <ChevronUp className="w-3.5 h-3.5" />
              </>
            ) : (
              <>
                <span>展开全文 ({text.length} 字)</span>
                <ChevronDown className="w-3.5 h-3.5" />
              </>
            )}
          </button>
        )}
      </div>
    );
  };

  const primaryViews: {
    key: OwnerFilter;
    label: string;
    count: number;
    icon: React.ReactNode;
    iconIdleCls: string;
    iconActiveCls: string;
    badgeTone?: 'default' | 'amber' | 'orange' | 'rose' | 'emerald';
    tip: string;
  }[] = [
    {
      key: 'mine',
      label: '我的会话',
      count:
        treeData?.pool_counts.mine ??
        contacts.filter((c) => isUserContactParticipant(c, user?.id) && !classifyContactPools(c).isNoiseReduced)
          .length,
      icon: <UserCheck className="w-3.5 h-3.5" />,
      iconIdleCls: 'bg-blue-50 text-[#2563EB] dark:bg-blue-950/50 dark:text-blue-400',
      iconActiveCls: 'bg-[#2563EB] text-white shadow-sm shadow-blue-500/25',
      tip: '归属在我名下的活跃与重点跟进会话（待培育与无效线索已自动降噪）',
    },
    {
      key: 'ai_takeover',
      label: 'AI 托管中',
      count:
        treeData?.pool_counts.ai_takeover ?? contacts.filter((c) => Boolean(c.ai_takeover)).length,
      icon: <Bot className="w-3.5 h-3.5" />,
      iconIdleCls: 'bg-emerald-50 text-emerald-600 dark:bg-emerald-950/50 dark:text-emerald-400',
      iconActiveCls: 'bg-emerald-600 text-white shadow-sm shadow-emerald-500/25',
      tip: '已开启 AI 自动回复托管的会话',
    },
    {
      key: 'pool_unassigned',
      label: '待分配公海',
      count: treeData?.pool_counts.pool_unassigned ?? 0,
      icon: <Globe2 className="w-3.5 h-3.5" />,
      iconIdleCls: 'bg-amber-50 text-amber-600 dark:bg-amber-950/50 dark:text-amber-400',
      iconActiveCls: 'bg-amber-500 text-white shadow-sm shadow-amber-500/25',
      badgeTone: 'amber',
      tip: '无坐席归属的常规待认领会话（不含待培育及无效线索池）',
    },
    {
      key: 'all',
      label: '全部会话',
      count: treeData?.pool_counts.all ?? contacts.length,
      icon: <Inbox className="w-3.5 h-3.5" />,
      iconIdleCls: 'bg-slate-200/75 text-[#475569] dark:bg-[#1E293B] dark:text-[#94A3B8]',
      iconActiveCls: 'bg-[#2563EB] text-white shadow-sm shadow-blue-500/25',
      tip: '权限范围内的全部客户会话',
    },
  ];

  const qualityPoolItems: {
    key: OwnerFilter;
    label: string;
    count: number;
    icon: React.ReactNode;
    iconCls: string;
    badgeTone?: 'default' | 'amber' | 'orange' | 'rose' | 'emerald';
    tip: string;
  }[] = [
    {
      key: 'pool_key',
      label: '重点客户池',
      count: treeData?.pool_counts.pool_key ?? 0,
      icon: <Flame className="w-[15px] h-[15px]" />,
      iconCls: 'text-rose-500 dark:text-rose-400',
      badgeTone: 'rose',
      tip: '高意向大客户与核心重点单（保留在我的会话中，高优盯盘）',
    },
    {
      key: 'pool_valid',
      label: '有效跟进池',
      count: treeData?.pool_counts.pool_valid ?? 0,
      icon: <BadgeCheck className="w-[15px] h-[15px]" />,
      iconCls: 'text-emerald-600 dark:text-emerald-400',
      badgeTone: 'emerald',
      tip: '确认属于真实采购意向的常规有效客户（保留在我的会话中）',
    },
    {
      key: 'pool_nurture',
      label: '待培育池',
      count: treeData?.pool_counts.pool_nurture ?? 0,
      icon: <Sprout className="w-[15px] h-[15px]" />,
      iconCls: 'text-amber-500 dark:text-amber-400',
      badgeTone: 'amber',
      tip: '暂缓成交或意向未明客户（自动从我的会话降噪，客户主动来信时自动激活）',
    },
    {
      key: 'pool_invalid',
      label: '无效线索池',
      count: treeData?.pool_counts.pool_invalid ?? 0,
      icon: <ArchiveX className="w-[15px] h-[15px]" />,
      iconCls: 'text-[#94A3B8] dark:text-[#64748B]',
      badgeTone: 'default',
      tip: '广告推销 / 空错号等无效线索（自动释放坐席归属并降噪）',
    },
  ];

  const whisperMentionChips = useMemo(() => {
    const chips: { label: string; insert: string }[] = [];
    const seenIds = new Set<number>();

    const addChip = (uid: number, rawName?: string) => {
      if (!uid || uid === user?.id || seenIds.has(uid)) return;
      const name = (
        rawName ||
        teamUsers.find((u) => u.id === uid)?.display_name ||
        treeData?.seats.find((s) => s.user_id === uid)?.display_name ||
        ''
      ).trim();
      if (!name) return;
      seenIds.add(uid);
      chips.push({
        label: `@${name}`,
        insert: `@${name} `,
      });
    };

    if (activeContact?.is_group) {
      if (activeContact.owner_user_id) {
        addChip(activeContact.owner_user_id, activeOwnerName);
      }
      for (const cl of groupCollaborators) {
        addChip(cl.user_id, cl.display_name);
      }
    }

    if (user?.role === 'admin') {
      const ownerId = activeContact?.owner_user_id;
      if (ownerId && ownerId !== user.id) {
        addChip(ownerId, activeOwnerName);
      }

      const otherAdmins =
        teamUsers.length > 0
          ? teamUsers
              .filter((u) => u.role === 'admin' && u.id !== user.id && !seenIds.has(u.id))
              .map((u) => ({ user_id: u.id, display_name: u.display_name }))
          : (treeData?.admins || []).filter((a) => a.user_id !== user.id && !seenIds.has(a.user_id));

      for (const adm of otherAdmins.slice(0, 2)) {
        addChip(adm.user_id, adm.display_name);
      }
      return chips;
    }

    const admins = (treeData?.admins || []).filter((a) => a.user_id !== user?.id);
    for (const adm of admins.slice(0, 3)) {
      addChip(adm.user_id, adm.display_name);
    }
    if (chips.length > 0) return chips;
    return [{ label: '@管理员', insert: '@管理员 ' }];
  }, [
    user?.role,
    user?.id,
    activeContact?.is_group,
    activeContact?.owner_user_id,
    activeOwnerName,
    groupCollaborators,
    teamUsers,
    treeData?.seats,
    treeData?.admins,
  ]);

  const isEmailMasked = Boolean(activeContact?.email && activeContact.email.includes('*'));

  const toggleSection = (key: AccordionKey) => {
    setAccOpen((prev) => ({ ...prev, [key]: !prev[key] }));
  };

  return (
    <div className="flex-1 min-w-0 flex h-full overflow-hidden">
      {/* 左一栏：置顶视图 + 自定义视图 + 团队坐席 + 线索流转池（可折叠窄轨） */}
      <aside
        className={`${
          ownerTreeCollapsed ? 'w-[56px]' : 'w-[224px]'
        } border-r border-[#E2E8F0] dark:border-[#222B3C] bg-[#F6F8FB] dark:bg-[#0D1320] flex flex-col shrink-0 transition-[width] duration-200 select-none`}
      >
        <div className="h-[52px] px-3 border-b border-[#E2E8F0] dark:border-[#222B3C] flex items-center justify-between gap-2 shrink-0">
          {!ownerTreeCollapsed && (
            <div className="flex items-center gap-2 min-w-0">
              <span className="text-[13.5px] font-semibold text-[#0F172A] dark:text-white truncate">
                聊天视图
              </span>
              <span className="px-1.5 py-0.5 rounded-md bg-[#E2E8F0]/80 dark:bg-[#1E293B] text-[11px] font-mono font-medium text-[#64748B] dark:text-[#94A3B8] leading-none">
                {treeData?.pool_counts.all ?? contacts.length}
              </span>
            </div>
          )}
          <button
            type="button"
            onClick={toggleOwnerTree}
            title={ownerTreeCollapsed ? '展开聊天视图栏' : '收起聊天视图栏'}
            className={`w-7 h-7 rounded-lg text-[#64748B] hover:text-[#0F172A] dark:hover:text-white hover:bg-white dark:hover:bg-[#192234] flex items-center justify-center transition-colors shrink-0 ${
              ownerTreeCollapsed ? 'mx-auto' : ''
            }`}
          >
            {ownerTreeCollapsed ? (
              <PanelLeftOpen className="w-4 h-4" />
            ) : (
              <PanelLeftClose className="w-4 h-4" />
            )}
          </button>
        </div>

        {ownerTreeCollapsed ? (
          <div className="flex-1 flex flex-col items-center py-3 gap-1.5 overflow-y-auto">
            {primaryViews.map((pv) => {
              const active = !activeCustomViewId && ownerFilter === pv.key;
              return (
                <button
                  key={String(pv.key)}
                  type="button"
                  onClick={() => {
                    setActiveCustomViewId(null);
                    setOwnerFilter(pv.key);
                  }}
                  title={`${pv.label} (${pv.count})`}
                  className={`relative w-9 h-9 rounded-xl flex items-center justify-center transition-all ${
                    active
                      ? 'bg-white dark:bg-[#192234] text-[#2563EB] dark:text-[#60A5FA] shadow-[0_1px_3px_rgba(15,23,42,0.08),0_0_0_1px_rgba(37,99,235,0.22)] dark:shadow-none dark:ring-1 dark:ring-[#2A3954]'
                      : 'text-[#64748B] dark:text-[#94A3B8] hover:text-[#0F172A] dark:hover:text-white hover:bg-white/70 dark:hover:bg-[#151D2C]'
                  }`}
                >
                  {pv.icon}
                  {pv.key === 'pool_unassigned' && pv.count > 0 && (
                    <span className="absolute top-1.5 right-1.5 w-1.5 h-1.5 rounded-full bg-amber-500 ring-2 ring-[#F6F8FB] dark:ring-[#0D1320]" />
                  )}
                </button>
              );
            })}
            <div className="w-5 border-t border-[#E2E8F0] dark:border-[#1E293B] my-1" />
            {qualityPoolItems.map((item) => {
              const active = !activeCustomViewId && ownerFilter === item.key;
              return (
                <button
                  key={String(item.key)}
                  type="button"
                  onClick={() => {
                    setActiveCustomViewId(null);
                    setOwnerFilter(item.key);
                  }}
                  title={`${item.label} (${item.count})`}
                  className={`relative w-9 h-9 rounded-xl flex items-center justify-center transition-all ${
                    active
                      ? 'bg-white dark:bg-[#192234] text-[#2563EB] dark:text-[#60A5FA] shadow-[0_1px_3px_rgba(15,23,42,0.08),0_0_0_1px_rgba(37,99,235,0.22)] dark:shadow-none dark:ring-1 dark:ring-[#2A3954]'
                      : `${item.iconCls} hover:bg-white/70 dark:hover:bg-[#151D2C]`
                  }`}
                >
                  {item.icon}
                </button>
              );
            })}
          </div>
        ) : (
          <div className="flex-1 overflow-y-auto px-2.5 py-2.5 space-y-3.5">
            {/* 区块 A：一级置顶高频视图（我的 / AI 托管 / 待分配公海 / 全部） */}
            <div className="space-y-1">
              {primaryViews.map((pv) => {
                const active = !activeCustomViewId && ownerFilter === pv.key;
                return (
                  <button
                    key={String(pv.key)}
                    type="button"
                    title={pv.tip}
                    onClick={() => {
                      setActiveCustomViewId(null);
                      setOwnerFilter(pv.key);
                    }}
                    className={`group w-full h-9 px-2 rounded-xl text-[13px] flex items-center justify-between gap-2 transition-all ${
                      active
                        ? 'bg-white dark:bg-[#192234] text-[#0F172A] dark:text-white font-semibold shadow-[0_1px_3px_rgba(15,23,42,0.06),0_0_0_1px_rgba(15,23,42,0.05)] dark:shadow-none dark:ring-1 dark:ring-[#2A3954]'
                        : 'text-[#334155] dark:text-[#CBD5E1] hover:bg-white/65 dark:hover:bg-[#141C2B] hover:text-[#0F172A] dark:hover:text-white font-medium'
                    }`}
                  >
                    <span className="flex items-center gap-2 min-w-0">
                      <span
                        className={`w-6 h-6 rounded-lg flex items-center justify-center shrink-0 transition-colors ${
                          active ? pv.iconActiveCls : pv.iconIdleCls
                        }`}
                      >
                        {pv.icon}
                      </span>
                      <span className="truncate">{pv.label}</span>
                    </span>
                    {renderSidebarCount(pv.count, { active, tone: pv.badgeTone })}
                  </button>
                );
              })}
            </div>

            {/* 区块 B：自定义视图（+ 保存当前筛选书签） */}
            <div className="space-y-1.5 pt-2.5 border-t border-[#E2E8F0]/80 dark:border-[#1E293B]">
              <div className="px-1.5 flex items-center justify-between gap-1">
                <span className="flex items-center gap-1.5 text-[11px] font-semibold tracking-wide text-[#94A3B8] dark:text-[#64748B]">
                  <Bookmark className="w-3 h-3 text-[#94A3B8]" />
                  <span>自定义视图</span>
                </span>
                <button
                  type="button"
                  onClick={() => setSaveViewFormOpen((v) => !v)}
                  className="px-1.5 py-0.5 rounded-md text-[11.5px] font-medium text-[#2563EB] dark:text-[#60A5FA] hover:bg-[#EFF6FF] dark:hover:bg-[#1E3A8A]/30 transition-colors"
                >
                  + 保存当前
                </button>
              </div>

              {saveViewFormOpen && (
                <div className="p-2 rounded-xl bg-white dark:bg-[#141B29] border border-[#93C5FD] dark:border-[#1E40AF] shadow-sm space-y-1.5">
                  <input
                    type="text"
                    autoFocus
                    value={saveViewName}
                    onChange={(e) => setSaveViewName(e.target.value)}
                    onKeyDown={(e) => {
                      if (e.key === 'Enter') handleSaveCustomView();
                      if (e.key === 'Escape') setSaveViewFormOpen(false);
                    }}
                    placeholder="输入视图名称..."
                    className="w-full h-7 px-2 rounded-lg border border-[#CBD5E1] dark:border-[#2A3548] bg-[#F8FAFC] dark:bg-[#0D121D] text-xs text-[#0F172A] dark:text-white focus:outline-none focus:border-[#2563EB]"
                  />
                  <div className="flex items-center justify-end gap-1">
                    <button
                      type="button"
                      onClick={() => setSaveViewFormOpen(false)}
                      className="h-6 px-2 text-xs text-[#64748B] hover:text-[#0F172A] dark:hover:text-white"
                    >
                      取消
                    </button>
                    <button
                      type="button"
                      onClick={handleSaveCustomView}
                      className="h-6 px-2.5 rounded-md bg-[#2563EB] text-white text-xs font-medium"
                    >
                      保存
                    </button>
                  </div>
                </div>
              )}

              <div className="space-y-0.5">
                {customViews.map((cv) => {
                  const active = activeCustomViewId === cv.id;
                  return (
                    <div
                      key={cv.id}
                      className={`group flex items-center gap-1 rounded-xl px-2.5 h-8 text-[12.5px] transition-all ${
                        active
                          ? 'bg-white dark:bg-[#192234] text-[#0F172A] dark:text-white font-semibold shadow-[0_1px_3px_rgba(15,23,42,0.06),0_0_0_1px_rgba(15,23,42,0.05)] dark:shadow-none dark:ring-1 dark:ring-[#2A3954]'
                          : 'text-[#475569] dark:text-[#CBD5E1] hover:bg-white/65 dark:hover:bg-[#141C2B] hover:text-[#0F172A] dark:hover:text-white font-medium'
                      }`}
                    >
                      <button
                        type="button"
                        onClick={() => handleApplyCustomView(cv)}
                        className="flex-1 min-w-0 flex items-center gap-2 text-left"
                      >
                        <span className="shrink-0 text-[13px] leading-none">{cv.icon}</span>
                        <span className="truncate">{cv.name}</span>
                      </button>
                      <button
                        type="button"
                        onClick={() => handleDeleteCustomView(cv.id)}
                        title="移除自定义视图"
                        className="opacity-0 group-hover:opacity-100 text-[#94A3B8] hover:text-rose-600 p-0.5 rounded transition-opacity shrink-0"
                      >
                        <X className="w-3 h-3" />
                      </button>
                    </div>
                  );
                })}
              </div>
            </div>

            {/* 区块 C：团队坐席（独立分组 + 树形引导竖线 + 微缩头像） */}
            <div className="space-y-1.5 pt-2.5 border-t border-[#E2E8F0]/80 dark:border-[#1E293B]">
              <div className="px-1.5 flex items-center justify-between gap-1">
                <span className="flex items-center gap-1.5 text-[11px] font-semibold tracking-wide text-[#94A3B8] dark:text-[#64748B]">
                  <Users className="w-3.5 h-3.5 text-[#94A3B8]" />
                  <span>团队坐席</span>
                </span>
                <span className="font-mono text-[11px] text-[#94A3B8] dark:text-[#64748B]">
                  {(treeData?.seats || []).length} 人
                </span>
              </div>

              <div className="space-y-1">
                {groupedSeats.map((grp) => {
                  const collapsed = !!collapsedGroups[grp.groupName];
                  return (
                    <div key={grp.groupName} className="space-y-0.5">
                      <button
                        type="button"
                        onClick={() =>
                          setCollapsedGroups((p) => ({
                            ...p,
                            [grp.groupName]: !collapsed,
                          }))
                        }
                        className="group w-full h-8 px-2 rounded-lg hover:bg-white/70 dark:hover:bg-[#141C2B] flex items-center justify-between gap-1.5 text-[12.5px] font-semibold text-[#334155] dark:text-[#CBD5E1] transition-colors"
                      >
                        <span className="flex items-center gap-1.5 min-w-0">
                          <ChevronRight
                            className={`w-3.5 h-3.5 text-[#94A3B8] shrink-0 transition-transform duration-150 ${
                              collapsed ? '' : 'rotate-90 text-[#64748B]'
                            }`}
                          />
                          <span className="truncate">{grp.groupName}</span>
                        </span>
                        {renderSidebarCount(grp.totalCount)}
                      </button>

                      {!collapsed && (
                        <div className="ml-[15px] pl-2.5 border-l border-[#CBD5E1]/80 dark:border-[#263246] space-y-0.5 py-0.5">
                          {grp.members.map((seat) => {
                            const active = !activeCustomViewId && ownerFilter === seat.user_id;
                            const dotColor = seat.private_channel_online
                              ? 'bg-emerald-500'
                              : seat.has_private_channel
                              ? 'bg-amber-500'
                              : 'bg-slate-300 dark:bg-slate-600';
                            const statusTip = seat.private_channel_online
                              ? `${seat.display_name} · 个人号「${seat.private_channel_name || '已连接'}」在线`
                              : seat.has_private_channel
                              ? `${seat.display_name} · 个人号已绑定但当前离线`
                              : `${seat.display_name} · 暂未绑定个人号`;

                            return (
                              <button
                                key={seat.user_id}
                                type="button"
                                title={statusTip}
                                onClick={() => {
                                  setActiveCustomViewId(null);
                                  setOwnerFilter(seat.user_id);
                                }}
                                className={`group w-full h-8 px-2 rounded-xl text-[12.5px] flex items-center justify-between gap-2 transition-all ${
                                  active
                                    ? 'bg-white dark:bg-[#192234] text-[#0F172A] dark:text-white font-semibold shadow-[0_1px_3px_rgba(15,23,42,0.06),0_0_0_1px_rgba(15,23,42,0.05)] dark:shadow-none dark:ring-1 dark:ring-[#2A3954]'
                                    : 'text-[#475569] dark:text-[#CBD5E1] hover:bg-white/65 dark:hover:bg-[#141C2B] hover:text-[#0F172A] dark:hover:text-white font-medium'
                                }`}
                              >
                                <span className="flex items-center gap-2 min-w-0">
                                  <SeatMicroAvatar
                                    name={seat.display_name || seat.username}
                                    src={seat.avatar_url}
                                    dotColor={dotColor}
                                    active={active}
                                  />
                                  <span className="truncate">{seat.display_name}</span>
                                  {seat.user_id === user?.id && (
                                    <span className="px-1 py-px rounded bg-[#EFF6FF] dark:bg-[#1E3A8A]/45 text-[10px] font-semibold text-[#2563EB] dark:text-[#60A5FA] leading-none shrink-0">
                                      我
                                    </span>
                                  )}
                                </span>
                                {renderSidebarCount(seat.contact_count, { active })}
                              </button>
                            );
                          })}
                        </div>
                      )}
                    </div>
                  );
                })}
              </div>
            </div>

            {/* 区块 D：客户价值分层（4 池体系 + 语义图标） */}
            <div className="space-y-1.5 pt-2.5 border-t border-[#E2E8F0]/80 dark:border-[#1E293B]">
              <div className="px-1.5 text-[11px] font-semibold tracking-wide text-[#94A3B8] dark:text-[#64748B]">
                客户价值分层
              </div>
              <div className="space-y-0.5">
                {qualityPoolItems.map((item) => {
                  const active = !activeCustomViewId && ownerFilter === item.key;
                  return (
                    <button
                      key={String(item.key)}
                      type="button"
                      title={item.tip}
                      onClick={() => {
                        setActiveCustomViewId(null);
                        setOwnerFilter(item.key);
                      }}
                      className={`group w-full h-[34px] px-2.5 rounded-xl text-[12.5px] flex items-center justify-between gap-2 transition-all ${
                        active
                          ? 'bg-white dark:bg-[#192234] text-[#0F172A] dark:text-white font-semibold shadow-[0_1px_3px_rgba(15,23,42,0.06),0_0_0_1px_rgba(15,23,42,0.05)] dark:shadow-none dark:ring-1 dark:ring-[#2A3954]'
                          : 'text-[#475569] dark:text-[#CBD5E1] hover:bg-white/65 dark:hover:bg-[#141C2B] hover:text-[#0F172A] dark:hover:text-white font-medium'
                      }`}
                    >
                      <span className="flex items-center gap-2 min-w-0">
                        <span
                          className={`shrink-0 flex items-center justify-center ${
                            active ? 'text-[#2563EB] dark:text-[#60A5FA]' : item.iconCls
                          }`}
                        >
                          {item.icon}
                        </span>
                        <span className="truncate">{item.label}</span>
                      </span>
                      {renderSidebarCount(item.count, { active, tone: item.badgeTone })}
                    </button>
                  );
                })}
              </div>
            </div>
          </div>
        )}
      </aside>

      {/* 左二栏：高信噪比会话队列（未回视角 + [超时] 预警 + 渠道角标 + 客户标签） */}
      <section className="w-[306px] border-r border-[#E2E8F0] dark:border-[#222B3C] flex flex-col bg-[#F8FAFC]/80 dark:bg-[#0F1522] shrink-0">
        <div className="p-3 border-b border-[#E2E8F0] dark:border-[#222B3C] space-y-2.5">
          <div className="flex items-center justify-between gap-2">
            <div className="flex items-center gap-2 min-w-0">
              <h2 className="text-[14.5px] font-semibold text-[#0F172A] dark:text-white truncate">
                {queueHeadingLabel}
              </h2>
              <span className="px-2 py-0.5 rounded-full bg-[#E2E8F0]/75 dark:bg-[#1E293B] text-xs font-mono text-[#475569] dark:text-[#94A3B8]">
                {filteredContacts.length}
              </span>
            </div>

            {hasResettableScope && (
              <button
                type="button"
                onClick={handleResetAllViews}
                title="清除视图与筛选，回到全部会话"
                className="inline-flex items-center gap-1 px-2 py-0.5 rounded-md bg-[#EFF6FF] dark:bg-[#1E3A8A]/35 text-[#2563EB] dark:text-[#60A5FA] text-xs font-medium shrink-0 hover:opacity-85"
              >
                <span>清除视图</span>
                <X className="w-3 h-3" />
              </button>
            )}
          </div>

          {/* 搜索框 + 筛选按钮同行合并 */}
          <div ref={filterPopoverRef} className="flex items-center gap-1.5 relative">
            <div className="relative flex-1 min-w-0">
              <Search className="w-3.5 h-3.5 text-[#94A3B8] absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none" />
              <input
                type="text"
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                placeholder="搜索客户名、邮箱、国家或号码..."
                className="w-full h-8 pl-8 pr-7 text-xs rounded-lg border border-[#CBD5E1]/90 dark:border-[#2A3548] bg-white dark:bg-[#121826] text-[#0F172A] dark:text-[#F1F5F9] placeholder:text-[#94A3B8] focus:outline-none focus:border-[#2563EB] focus:ring-2 focus:ring-[#2563EB]/15 transition-all"
              />
              {search && (
                <button
                  type="button"
                  onClick={() => setSearch('')}
                  className="absolute right-2 top-1/2 -translate-y-1/2 text-[#94A3B8] hover:text-[#475569]"
                >
                  <X className="w-3.5 h-3.5" />
                </button>
              )}
            </div>

            <button
              type="button"
              onClick={() => setFilterPopoverOpen((v) => !v)}
              className={`h-8 px-2.5 rounded-lg border text-xs font-medium inline-flex items-center gap-1 shrink-0 transition-colors ${
                activeFilterCount > 0 || filterPopoverOpen
                  ? 'border-[#2563EB] bg-[#EFF6FF] text-[#2563EB] dark:bg-[#1E3A8A]/40 dark:text-[#60A5FA]'
                  : 'border-[#CBD5E1]/90 dark:border-[#2A3548] bg-white dark:bg-[#121826] text-[#475569] dark:text-[#CBD5E1] hover:border-[#2563EB]'
              }`}
            >
              <SlidersHorizontal className="w-3.5 h-3.5" />
              <span>筛选</span>
              {activeFilterCount > 0 && (
                <span className="px-1 rounded-full bg-[#2563EB] text-white font-mono text-xs leading-tight">
                  {activeFilterCount}
                </span>
              )}
            </button>

            {filterPopoverOpen && (
              <div className="absolute right-0 top-full mt-1.5 w-72 max-h-[calc(100vh-140px)] overflow-y-auto rounded-xl ui-float p-2.5 z-40 space-y-2.5">
                <div className="flex items-center justify-between">
                  <span className="text-xs font-semibold text-[#0F172A] dark:text-white">
                    组合筛选条件
                  </span>
                  {activeFilterCount > 0 && (
                    <button
                      type="button"
                      onClick={() => {
                        setStageFilterKey(null);
                        setTagFilterLabel(null);
                        setFilterUnlinkedOnly(false);
                        setFilterSharedMainOnly(false);
                        setFilterTimeoutOnly(false);
                        setActiveCustomViewId(null);
                      }}
                      className="text-xs text-[#2563EB] hover:underline"
                    >
                      清空全部
                    </button>
                  )}
                </div>

                <div className="space-y-1.5">
                  <label className="flex items-center gap-2 text-xs text-[#334155] dark:text-[#CBD5E1] cursor-pointer">
                    <input
                      type="checkbox"
                      checked={filterTimeoutOnly}
                      onChange={(e) => {
                        setActiveCustomViewId(null);
                        setFilterTimeoutOnly(e.target.checked);
                      }}
                      className="rounded border-[#CBD5E1]"
                    />
                    <span>仅看 SLA 超时未回客户 (&ge;15m)</span>
                  </label>
                  <label className="flex items-center gap-2 text-xs text-[#334155] dark:text-[#CBD5E1] cursor-pointer">
                    <input
                      type="checkbox"
                      checked={filterUnlinkedOnly}
                      onChange={(e) => {
                        setActiveCustomViewId(null);
                        setFilterUnlinkedOnly(e.target.checked);
                      }}
                      className="rounded border-[#CBD5E1]"
                    />
                    <span>仅看个人号待关联</span>
                  </label>
                  <label className="flex items-center gap-2 text-xs text-[#334155] dark:text-[#CBD5E1] cursor-pointer">
                    <input
                      type="checkbox"
                      checked={filterSharedMainOnly}
                      onChange={(e) => {
                        setActiveCustomViewId(null);
                        setFilterSharedMainOnly(e.target.checked);
                      }}
                      className="rounded border-[#CBD5E1]"
                    />
                    <span>仅看公共主号进线</span>
                  </label>
                </div>

                <div className="border-t border-[#F1F5F9] dark:border-[#222B3C] pt-2 space-y-1.5">
                  <div className="flex items-center justify-between gap-2">
                    <span className="text-xs font-medium text-[#94A3B8]">按客户标签筛选</span>
                    {tagFilterLabel !== null && (
                      <button
                        type="button"
                        onClick={() => {
                          setActiveCustomViewId(null);
                          setTagFilterLabel(null);
                        }}
                        className="text-xs text-[#2563EB] hover:underline"
                      >
                        清除标签
                      </button>
                    )}
                  </div>
                  <div className="flex flex-wrap gap-1.5 max-h-36 overflow-y-auto pr-0.5">
                    <button
                      type="button"
                      onClick={() => {
                        setActiveCustomViewId(null);
                        setTagFilterLabel(null);
                      }}
                      className={`px-2 py-1 rounded-md border text-xs inline-flex items-center gap-1 transition-colors ${
                        tagFilterLabel === null
                          ? 'border-[#93C5FD] bg-[#EFF6FF] dark:bg-[#1E3A8A]/35 dark:border-[#2563EB]/60 text-[#2563EB] dark:text-[#60A5FA] font-semibold'
                          : 'border-[#E2E8F0] dark:border-[#2A3548] bg-[#F8FAFC] dark:bg-[#151D2C] text-[#475569] dark:text-[#CBD5E1] hover:border-[#2563EB]/50'
                      }`}
                    >
                      <span>全部</span>
                    </button>
                    {filterTagOptions.map((tg) => {
                      const isSel = tagFilterLabel === tg.label;
                      const dotCls = tg.color ? getColorMeta(tg.color).dotClass : 'bg-[#2563EB]';
                      return (
                        <button
                          key={tg.label}
                          type="button"
                          onClick={() => {
                            setActiveCustomViewId(null);
                            setTagFilterLabel(isSel ? null : tg.label);
                          }}
                          className={`px-2 py-1 rounded-md border text-xs inline-flex items-center gap-1 transition-all ${
                            isSel
                              ? `${resolveTagPillClass(tg.label, tagDict)} font-semibold ring-2 ring-[#2563EB]/25`
                              : 'border-[#E2E8F0] dark:border-[#2A3548] bg-white dark:bg-[#151D2C] text-[#334155] dark:text-[#CBD5E1] hover:border-[#2563EB]/50'
                          }`}
                        >
                          <span className={`w-1.5 h-1.5 rounded-full shrink-0 ${dotCls}`} />
                          <span className="truncate max-w-[96px]">{tg.label}</span>
                          <span className="font-mono text-[11px] opacity-70">
                            {tagCountMap[tg.label] || 0}
                          </span>
                        </button>
                      );
                    })}
                  </div>
                </div>

                <div className="border-t border-[#F1F5F9] dark:border-[#222B3C] pt-2 space-y-1">
                  <div className="text-xs font-medium text-[#94A3B8]">按跟进阶段筛选</div>
                  <div className="max-h-48 overflow-y-auto space-y-0.5">
                    <button
                      type="button"
                      onClick={() => {
                        setActiveCustomViewId(null);
                        setStageFilterKey(null);
                      }}
                      className={`w-full h-7.5 px-2 rounded-lg text-xs flex items-center justify-between ${
                        stageFilterKey === null
                          ? 'bg-[#EFF6FF] dark:bg-[#1E3A8A]/35 text-[#2563EB] dark:text-[#60A5FA] font-semibold'
                          : 'text-[#334155] dark:text-[#CBD5E1] hover:bg-[#F8FAFC] dark:hover:bg-[#192234]'
                      }`}
                    >
                      <span>全部阶段</span>
                      <span className="font-mono text-xs text-[#94A3B8]">
                        {ownerScopedContacts.length}
                      </span>
                    </button>
                    {stageDict.map((st) => {
                      const cm = getColorMeta(st.color);
                      const isSel = stageFilterKey === st.key;
                      return (
                        <button
                          key={st.key}
                          type="button"
                          onClick={() => {
                            setActiveCustomViewId(null);
                            setStageFilterKey(isSel ? null : st.key);
                          }}
                          className={`w-full h-7.5 px-2 rounded-lg text-xs flex items-center justify-between gap-2 ${
                            isSel
                              ? 'bg-[#EFF6FF] dark:bg-[#1E3A8A]/35 text-[#2563EB] dark:text-[#60A5FA] font-semibold'
                              : 'text-[#334155] dark:text-[#CBD5E1] hover:bg-[#F8FAFC] dark:hover:bg-[#192234]'
                          }`}
                        >
                          <span className="flex items-center gap-2 min-w-0">
                            <span className={`w-2 h-2 rounded-full shrink-0 ${cm.dotClass}`} />
                            <span className="truncate">{st.label}</span>
                          </span>
                          <span className="font-mono text-xs text-[#94A3B8]">
                            {stageCountMap[st.key] || 0}
                          </span>
                        </button>
                      );
                    })}
                  </div>
                </div>

                {user?.role === 'admin' && (
                  <div className="border-t border-[#F1F5F9] dark:border-[#222B3C] pt-1.5 space-y-0.5">
                    <button
                      type="button"
                      onClick={() => {
                        setFilterPopoverOpen(false);
                        openDictModal('tags');
                      }}
                      className="w-full h-7.5 px-2 rounded-lg text-xs font-medium text-[#64748B] hover:text-[#2563EB] hover:bg-[#F8FAFC] dark:hover:bg-[#192234] flex items-center gap-1.5 transition-colors"
                    >
                      <Settings2 className="w-3.5 h-3.5" />
                      <span>配置客户标签字典...</span>
                    </button>
                    <button
                      type="button"
                      onClick={() => {
                        setFilterPopoverOpen(false);
                        openDictModal('stages');
                      }}
                      className="w-full h-7.5 px-2 rounded-lg text-xs font-medium text-[#64748B] hover:text-[#2563EB] hover:bg-[#F8FAFC] dark:hover:bg-[#192234] flex items-center gap-1.5 transition-colors"
                    >
                      <Settings2 className="w-3.5 h-3.5" />
                      <span>配置跟进阶段字典...</span>
                    </button>
                  </div>
                )}
              </div>
            )}
          </div>

          {/* 会话类型切换：全部 | 单聊 | 群聊 */}
          <div className="grid grid-cols-3 gap-1 p-1 rounded-lg bg-[#EEF2F6] dark:bg-[#0D121D] border border-[#E2E8F0]/80 dark:border-[#222B3C]">
            {(
              [
                { value: 'all', label: `全部(${ownerScopedContacts.length})` },
                { value: 'direct', label: `单聊(${directChatCount})` },
                { value: 'group', label: `群聊(${groupChatCount})` },
              ] as { value: 'all' | 'direct' | 'group'; label: string }[]
            ).map((tab) => {
              const active = chatTypeFilter === tab.value;
              return (
                <button
                  key={tab.value}
                  type="button"
                  onClick={() => setChatTypeFilter(tab.value)}
                  className={`h-6.5 rounded-md text-[11.5px] font-medium transition-all truncate px-1 inline-flex items-center justify-center gap-1 ${
                    active
                      ? 'bg-white dark:bg-[#1E293B] text-[#0F172A] dark:text-white shadow-sm font-semibold'
                      : 'text-[#64748B] dark:text-[#94A3B8] hover:text-[#0F172A] dark:hover:text-white'
                  }`}
                >
                  {tab.value === 'group' && <Users className="w-3 h-3 shrink-0 text-violet-500" />}
                  <span className="truncate">{tab.label}</span>
                </button>
              );
            })}
          </div>

          {/* 四段快捷视角切换：全部 | 未读 | 未回 | 有效 */}
          <div className="grid grid-cols-4 gap-1 p-1 rounded-lg bg-[#EEF2F6] dark:bg-[#0D121D] border border-[#E2E8F0]/80 dark:border-[#222B3C]">
            {(
              [
                { value: 'all', label: '全部' },
                { value: 'unread', label: `未读${unreadCount > 0 ? `(${unreadCount})` : ''}` },
                {
                  value: 'unreplied',
                  label: `未回${unrepliedCount > 0 ? `(${unrepliedCount})` : ''}`,
                },
                { value: 'valid', label: `有效${validCount > 0 ? `(${validCount})` : ''}` },
              ] as { value: QuickScopeFilter; label: string }[]
            ).map((tab) => {
              const active = quickScope === tab.value;
              return (
                <button
                  key={tab.value}
                  type="button"
                  onClick={() => {
                    setActiveCustomViewId(null);
                    if (tab.value === 'unread' && quickScope === 'unread') {
                      setUnreadScopeRetainedId(null);
                    }
                    setQuickScope(tab.value);
                  }}
                  className={`h-7 rounded-md text-xs font-medium transition-all truncate px-1 ${
                    active
                      ? 'bg-white dark:bg-[#1E293B] text-[#0F172A] dark:text-white shadow-sm'
                      : 'text-[#64748B] dark:text-[#94A3B8] hover:text-[#0F172A] dark:hover:text-white'
                  }`}
                >
                  {tab.label}
                </button>
              );
            })}
          </div>
        </div>

        <div className="flex-1 overflow-y-auto p-2 space-y-1">
          {filteredContacts.map((ct) => {
            const selected = selectedId === ct.id;
            const ctQual = normalizeQual(ct.qual_status);
            const zoneBadge = formatCompactZoneBadge(ct.timezone);
            const zhCountry = formatCountryNameZh(ct.country_code);
            const contactTags = ct.tags || [];
            const visibleTags = contactTags.slice(0, 2);
            const extraTagCount = Math.max(0, contactTags.length - 2);
            const isWabaLast = ct.last_channel_type === 'waba_api';
            const isPrivateLast =
              !isWabaLast &&
              (ct.last_channel_mode === 'bound_private' ||
                (!ct.has_shared_main && ct.has_private_channel));
            const showChannelBadge =
              ct.has_waba_api ||
              ct.has_shared_main ||
              ct.has_private_channel ||
              ct.channel_count > 0;
            const unrepliedMins = ct.unreplied_minutes || 0;
            const isTimeout = ct.last_msg_direction === 'in' && unrepliedMins >= 15;
            const isPendingReply = ct.last_msg_direction === 'in' && !isTimeout;
            const hasUnreadWhisper = Boolean(
              ct.last_whisper_id &&
                ct.last_whisper_author_id !== user?.id &&
                (whisperReadMap[ct.id] || 0) < ct.last_whisper_id
            );

            return (
              <div
                key={ct.id}
                onClick={() => {
                  const wasAutoSelected = autoSelectedContactIdRef.current === ct.id;
                  autoSelectedContactIdRef.current = null;
                  if (quickScope === 'unread') {
                    if ((ct.unread_count || 0) > 0 || unreadScopeRetainedId === ct.id) {
                      setUnreadScopeRetainedId(ct.id);
                    } else {
                      setUnreadScopeRetainedId(null);
                    }
                  }
                  clearLocalContactUnread(ct.id);
                  if (selectedId === ct.id) {
                    if (wasAutoSelected || (ct.unread_count || 0) > 0) {
                      void markContactReadRemote(ct.id);
                    }
                  } else {
                    setSelectedId(ct.id);
                  }
                  if (ct.last_whisper_id) {
                    markWhisperRead(ct.id, ct.last_whisper_id);
                  }
                }}
                className={`p-2.5 rounded-xl cursor-pointer transition-all flex items-start gap-2.5 ${
                  selected
                    ? 'bg-white dark:bg-[#192234] shadow-[0_1px_3px_rgba(15,23,42,0.06),0_0_0_1px_rgba(37,99,235,0.28)]'
                    : hasUnreadWhisper
                    ? 'bg-amber-50/45 dark:bg-amber-950/20 ring-1 ring-amber-300/80 dark:ring-amber-700/60 hover:bg-amber-50/75 dark:hover:bg-amber-950/30'
                    : 'hover:bg-white/75 dark:hover:bg-[#151D2C]'
                }`}
              >
                {/* 头像 + 右下角通道角标 */}
                <div className="relative shrink-0">
                  <Avatar
                    name={ct.display_name}
                    src={buildMediaURL(ct.avatar_url)}
                    size="md"
                  />
                  {showChannelBadge && (
                    <span
                      title={
                        isWabaLast
                          ? '官方 Cloud API 进线'
                          : isPrivateLast
                          ? '个人扫码私号进线'
                          : '团队扫码主号进线'
                      }
                      className={`w-4 h-4 rounded-full text-white text-xs font-bold flex items-center justify-center ring-2 ring-[#F8FAFC] dark:ring-[#0F1522] absolute -bottom-0.5 -right-0.5 ${
                        isWabaLast
                          ? 'bg-emerald-600'
                          : isPrivateLast
                          ? 'bg-[#2563EB]'
                          : 'bg-indigo-600'
                      }`}
                    >
                      {isWabaLast ? 'W' : isPrivateLast ? '私' : '主'}
                    </span>
                  )}
                </div>

                <div className="min-w-0 flex-1 space-y-1">
                  {/* Row 1: 置顶 + 群聊标识 + 客户名 + 时间 */}
                  <div className="flex items-center justify-between gap-1.5">
                    <span className="flex items-center gap-1 min-w-0">
                      {ct.is_pinned && <Pin className="w-3 h-3 text-[#2563EB] shrink-0" />}
                      {ct.is_group && (
                        <span className="inline-flex items-center gap-0.5 px-1 py-0 rounded bg-violet-50 dark:bg-violet-950/60 border border-violet-200/80 dark:border-violet-800/70 text-[10px] font-semibold text-violet-700 dark:text-violet-300 shrink-0">
                          <Users className="w-2.5 h-2.5" />
                          <span>{ct.member_count ? `群·${ct.member_count}` : '群聊'}</span>
                        </span>
                      )}
                      <span className="text-[13.5px] font-semibold text-[#0F172A] dark:text-white truncate">
                        {ct.display_name}
                      </span>
                      {!ct.is_group && ctQual !== 'unprocessed' && (
                        <span
                          className={`px-1.5 py-px rounded border text-[10px] font-semibold leading-tight shrink-0 ${
                            ctQual === 'key'
                              ? 'bg-rose-50 dark:bg-rose-950/60 border-rose-200 dark:border-rose-800/70 text-rose-600 dark:text-rose-400'
                              : ctQual === 'valid'
                              ? 'bg-emerald-50 dark:bg-emerald-950/60 border-emerald-200 dark:border-emerald-800/70 text-emerald-700 dark:text-emerald-300'
                              : ctQual === 'nurture'
                              ? 'bg-amber-50 dark:bg-amber-950/60 border-amber-200 dark:border-amber-800/70 text-amber-700 dark:text-amber-300'
                              : 'bg-slate-100 dark:bg-slate-800 border-slate-200 dark:border-slate-700 text-slate-500 dark:text-slate-400'
                          }`}
                        >
                          {ctQual === 'key'
                            ? '重点'
                            : ctQual === 'valid'
                            ? '有效'
                            : ctQual === 'nurture'
                            ? '待培育'
                            : '无效'}
                        </span>
                      )}
                    </span>
                    <span className="whitespace-nowrap shrink-0 font-mono text-xs text-[#94A3B8]">
                      {ct.last_msg_at || ''}
                    </span>
                  </div>

                  {/* Row 2: [超时] / [待回] / ✓✓ 状态前缀 + 消息摘要 + 未读角标 */}
                  <div className="flex items-center justify-between gap-1.5">
                    <div className="flex items-center gap-1 min-w-0 flex-1 text-xs">
                      {isTimeout && (
                        <span className="px-1 rounded bg-rose-50 dark:bg-rose-950/60 text-rose-600 dark:text-rose-400 font-semibold shrink-0">
                          [超时 {formatTimeoutDuration(unrepliedMins)}]
                        </span>
                      )}
                      {isPendingReply && (
                        <span className="text-amber-600 dark:text-amber-400 font-semibold shrink-0">
                          [待回]
                        </span>
                      )}
                      {ct.last_msg_direction === 'out' && (
                        <span className="text-emerald-600 dark:text-emerald-400 font-semibold shrink-0">
                          ✓✓
                        </span>
                      )}
                      <p className="text-[#64748B] dark:text-[#94A3B8] truncate">
                        {ct.last_msg_preview || '暂无聊天消息'}
                      </p>
                    </div>
                    <div className="flex items-center gap-1 shrink-0">
                      {hasUnreadWhisper && (
                        <span
                          title={`${ct.last_whisper_author || '同事'}：${
                            ct.last_whisper_preview || '有一条新的内部批注'
                          }`}
                          className="px-1.5 py-0.5 rounded-md bg-amber-100 dark:bg-amber-950/75 border border-amber-300/90 dark:border-amber-700/80 text-amber-800 dark:text-amber-300 text-[10.5px] font-semibold inline-flex items-center gap-0.5 whitespace-nowrap"
                        >
                          <Lock className="w-2.5 h-2.5 shrink-0" />
                          <span>新批注</span>
                        </span>
                      )}
                      {ct.unread_count > 0 && (
                        <span className="min-w-[18px] h-[18px] px-1.5 rounded-full bg-rose-500 text-white font-mono text-xs font-semibold flex items-center justify-center shadow-sm shadow-rose-500/25">
                          {ct.unread_count}
                        </span>
                      )}
                    </div>
                  </div>

                  {/* Row 3: 客户业务标签 + 当地作息 */}
                  <div className="flex items-center justify-between gap-1.5 pt-0.5 text-xs min-h-[20px]">
                    <div className="flex items-center gap-1 min-w-0 overflow-hidden">
                      {visibleTags.map((tgLabel) => (
                        <span
                          key={tgLabel}
                          title={`全部标签：${contactTags.join('、')}`}
                          className={`inline-flex items-center px-1.5 py-px rounded border text-[11px] leading-[16px] font-medium overflow-hidden ${
                            extraTagCount > 0 ? 'max-w-[68px]' : 'max-w-[82px]'
                          } ${resolveTagPillClass(tgLabel, tagDict)}`}
                        >
                          <span className="truncate">{tgLabel}</span>
                        </span>
                      ))}
                      {extraTagCount > 0 && (
                        <span
                          title={`全部标签（${contactTags.length}）：${contactTags.join('、')}`}
                          className="inline-flex items-center px-1 py-px rounded bg-[#EEF2F6] dark:bg-[#1E293B] border border-[#CBD5E1]/70 dark:border-[#334155] text-[10.5px] leading-[16px] font-mono font-medium text-[#64748B] dark:text-[#94A3B8] shrink-0"
                        >
                          +{extraTagCount}
                        </span>
                      )}
                    </div>

                    {ct.is_group ? (
                      <span className="inline-flex items-center gap-1 shrink-0">
                        {(ct.collaborators?.length || 0) > 0 && (
                          <span
                            title={`协同可见：${[
                              ct.owner_name,
                              ...(ct.collaborators || []).map((cl) => cl.display_name),
                            ]
                              .filter(Boolean)
                              .join('、')}`}
                            className="px-1.5 py-px rounded bg-indigo-50 dark:bg-indigo-950/60 border border-indigo-200/80 dark:border-indigo-800/70 text-[10.5px] font-medium text-indigo-700 dark:text-indigo-300"
                          >
                            协同 · {(ct.collaborators?.length || 0) + (ct.owner_user_id ? 1 : 0)}人
                          </span>
                        )}
                        <span className="text-[11px] text-violet-600 dark:text-violet-400 font-medium">
                          WhatsApp 群聊
                        </span>
                      </span>
                    ) : zoneBadge ? (
                      <span
                        title={`${zhCountry ? `${zhCountry} · ` : ''}${zoneBadge.fullTZ}（${zoneBadge.phaseLabel}）`}
                        className="inline-flex items-center gap-1 shrink-0"
                      >
                        <span
                          className={`w-[16px] h-[16px] rounded-full flex items-center justify-center shrink-0 ${
                            zoneBadge.phase === 'day'
                              ? 'bg-emerald-100 text-emerald-600 dark:bg-emerald-950/70 dark:text-emerald-400'
                              : zoneBadge.phase === 'morning'
                              ? 'bg-amber-100 text-amber-600 dark:bg-amber-950/70 dark:text-amber-400'
                              : zoneBadge.phase === 'evening'
                              ? 'bg-slate-200/80 text-slate-600 dark:bg-slate-800 dark:text-slate-300'
                              : 'bg-indigo-100 text-indigo-600 dark:bg-indigo-950/80 dark:text-indigo-400'
                          }`}
                        >
                          {zoneBadge.phase === 'day' ? (
                            <Sun className="w-2.5 h-2.5" />
                          ) : zoneBadge.phase === 'morning' ? (
                            <Coffee className="w-2.5 h-2.5" />
                          ) : zoneBadge.phase === 'evening' ? (
                            <Clock className="w-2.5 h-2.5" />
                          ) : (
                            <Moon className="w-2.5 h-2.5 fill-current" />
                          )}
                        </span>
                        <span className="text-xs text-[#64748B] dark:text-[#94A3B8] font-mono leading-none">
                          {zoneBadge.time24}
                        </span>
                      </span>
                    ) : (
                      <span className="text-xs text-[#94A3B8] shrink-0">
                        {zhCountry || '匿名'}
                      </span>
                    )}
                  </div>
                </div>
              </div>
            );
          })}

          {filteredContacts.length === 0 && (() => {
            const isPoolEmpty =
              contacts.length > 0 &&
              !search.trim() &&
              quickScope === 'all' &&
              activeFilterCount === 0 &&
              !activeCustomViewId &&
              (ownerFilter === 'pool_unassigned' ||
                ownerFilter === 'pool_key' ||
                ownerFilter === 'pool_valid' ||
                ownerFilter === 'pool_nurture' ||
                ownerFilter === 'pool_invalid');

            const poolEmptyGuides: Record<PoolTargetKey, { title: string; desc: string }> = {
              pool_unassigned: {
                title: '待分配公海暂无会话',
                desc: '新进线未指派坐席的客户，或在右侧点击「移入池子 → 待分配公海」释放归属的会话会显示在此处',
              },
              pool_key: {
                title: '重点客户池暂无会话',
                desc: '在聊天顶栏点击「重点」，或在右侧点击「移入池子 → 重点客户池」即可标记高意向大客户并在此高优盯盘',
              },
              pool_valid: {
                title: '有效跟进池暂无会话',
                desc: '在聊天顶栏点击「有效」，或在右侧点击「移入池子 → 有效跟进池」即可归入真实意向采购客户',
              },
              pool_nurture: {
                title: '待培育池暂无客户',
                desc: '在聊天顶栏点击「待培育」，或在右侧点击「移入池子 → 待培育池」即可从主列表降噪沉淀，客户再来信时自动激活',
              },
              pool_invalid: {
                title: '无效线索池暂无记录',
                desc: '在聊天顶栏点击「无效」，或在右侧点击「移入池子 → 无效线索池」即可归档广告号、空错号并释放坐席归属',
              },
            };
            const poolGuide = isPoolEmpty ? poolEmptyGuides[ownerFilter as PoolTargetKey] : null;

            return (
              <div className="py-14 px-5 text-center space-y-3">
                <div className="w-10 h-10 rounded-xl bg-[#EFF6FF] dark:bg-[#1E3A8A]/30 text-[#2563EB] dark:text-[#60A5FA] flex items-center justify-center mx-auto">
                  <MessageSquarePlus className="w-5 h-5" />
                </div>
                <div className="space-y-1">
                  <p className="text-[13.5px] font-medium text-[#334155] dark:text-[#CBD5E1]">
                    {contacts.length === 0
                      ? '暂无客户会话'
                      : poolGuide
                      ? poolGuide.title
                      : '没有匹配的筛选结果'}
                  </p>
                  <p className="text-xs text-[#94A3B8] leading-relaxed">
                    {contacts.length === 0
                      ? enableSandboxSim
                        ? '绑定 WhatsApp 通道后自动接单，也可前往风控盾演练沙盘一键生成模拟买家会话'
                        : '接入 WhatsApp 通道后，新进线客户将自动在此建档并分配'
                      : poolGuide
                      ? poolGuide.desc
                      : '尝试切换左侧视图、状态标签或清空搜索词'}
                  </p>
                </div>
                {contacts.length === 0 && user?.role === 'admin' && (
                  <button
                    type="button"
                    onClick={() => setActiveTab(enableSandboxSim ? 'alerts' : 'channels')}
                    className="ui-btn-primary h-8 px-3.5 text-xs"
                  >
                    {enableSandboxSim ? '前往演练沙盘体验' : '前往配置 WhatsApp 通道'}
                  </button>
                )}
              </div>
            );
          })()}
        </div>
      </section>

      {/* 右侧统一区域：通栏精炼顶栏 + 下方栏 3（聊天流+输入舱）与栏 4（手风琴客户资料栏） */}
      <div className="flex-1 min-w-0 flex flex-col bg-white dark:bg-[#121826]">
        {activeContact ? (
          <>
            {/* 通栏精炼顶栏（横跨聊天区与右侧资料栏） */}
            <header className="min-h-[60px] px-4 py-2 border-b border-[#E2E8F0] dark:border-[#222B3C] flex items-center justify-between gap-3 shrink-0 bg-white dark:bg-[#121826]">
              <div className="flex items-center gap-3 min-w-0 flex-1">
                <Avatar
                  name={activeContact.display_name}
                  src={buildMediaURL(activeContact.avatar_url)}
                  size="md"
                  online={activeContact.is_group ? undefined : compass.isAwake}
                  onClick={
                    activeContact.avatar_url
                      ? () => setLightboxUrl(buildMediaURL(activeContact.avatar_url))
                      : undefined
                  }
                />

                <div className="min-w-0 flex items-center gap-2 flex-wrap">
                  {editingName ? (
                    <input
                      type="text"
                      autoFocus
                      value={nameDraft}
                      onChange={(e) => setNameDraft(e.target.value)}
                      onBlur={saveDisplayName}
                      onKeyDown={(e) => {
                        if (e.key === 'Enter') saveDisplayName();
                        if (e.key === 'Escape') {
                          setNameDraft(activeContact.display_name);
                          setEditingName(false);
                        }
                      }}
                      className="w-40 h-7 px-2 text-sm font-semibold rounded-md border border-[#2563EB] bg-white dark:bg-[#0D121D] text-[#0F172A] dark:text-white focus:outline-none"
                    />
                  ) : (
                    <div className="flex items-center gap-1 group/name min-w-0">
                      <span
                        onClick={() => {
                          setNameDraft(activeContact.display_name);
                          setEditingName(true);
                        }}
                        title="点击修改客户备注名称"
                        className="text-[15px] font-semibold text-[#0F172A] dark:text-white truncate cursor-pointer hover:text-[#2563EB] transition-colors max-w-[180px]"
                      >
                        {activeContact.display_name}
                      </span>
                      <button
                        type="button"
                        onClick={() => {
                          setNameDraft(activeContact.display_name);
                          setEditingName(true);
                        }}
                        title="修改客户备注名"
                        className="p-0.5 rounded text-[#94A3B8] hover:text-[#2563EB] opacity-65 group-hover/name:opacity-100 transition-opacity shrink-0"
                      >
                        <Pencil className="w-3 h-3" />
                      </button>
                    </div>
                  )}

                  {activeContact.is_group ? (
                    <div className="flex items-center gap-1.5 flex-wrap">
                      <Badge variant="violet">
                        <Users className="w-3 h-3" />
                        <span>
                          WhatsApp 群聊
                          {activeContact.member_count ? ` · ${activeContact.member_count} 人` : ''}
                        </span>
                      </Badge>
                      {activeContact.group_topic && (
                        <span
                          title={activeContact.group_topic}
                          className="hidden lg:inline-flex items-center px-2 py-0.5 rounded-md bg-[#F1F5F9] dark:bg-[#1E293B] text-xs text-[#475569] dark:text-[#94A3B8] max-w-[240px] truncate"
                        >
                          公告：{activeContact.group_topic}
                        </span>
                      )}
                      <Badge variant="emerald">群内防飞单实时审计</Badge>
                    </div>
                  ) : (
                    <>
                      {/* Sealo 特色：平铺一键客户价值定级组 */}
                      <div className="inline-flex items-center p-0.5 rounded-lg bg-[#EEF2F6] dark:bg-[#0D121D] border border-[#E2E8F0] dark:border-[#222B3C]">
                        {QUAL_OPTIONS.map((opt) => {
                          const active = normalizeQual(activeContact.qual_status) === opt.value;
                          return (
                            <button
                              key={opt.value}
                              type="button"
                              title={opt.tip}
                              onClick={() => handleQualChange(opt.value)}
                              className={`px-2 py-0.5 rounded-md text-xs font-medium transition-all ${
                                active
                                  ? opt.activeClass
                                  : 'text-[#64748B] dark:text-[#94A3B8] hover:text-[#0F172A] dark:hover:text-white'
                              }`}
                            >
                              {opt.label}
                            </button>
                          );
                        })}
                      </div>

                      {/* Sealo 特色：仅已建档客户展示漏斗阶段选择器；未建档访客显示「未建档访客 + 建档入库」 */}
                      {activeContact.is_crm_archived ? (
                        (() => {
                          const currStage = resolveStageMeta(activeContact.stage, stageDict);
                          const currColor = getColorMeta(currStage.color);
                          return (
                            <div className="flex items-center gap-1.5">
                              <span
                                title="已正式录入客户资产 CRM"
                                className="h-7 px-2 rounded-lg bg-emerald-50 dark:bg-emerald-950/50 border border-emerald-200 dark:border-emerald-800/70 text-xs font-medium text-emerald-700 dark:text-emerald-300 inline-flex items-center"
                              >
                                已建档
                              </span>
                              <div ref={headerStageMenuRef} className="relative">
                                <button
                                  type="button"
                                  onClick={() => setHeaderStageMenuOpen((v) => !v)}
                                  className={`h-7 px-2.5 rounded-lg border text-xs font-semibold inline-flex items-center gap-1.5 transition-all ${currColor.pillClass}`}
                                  title="点击切换客户跟进阶段"
                                >
                                  <span className={`w-2 h-2 rounded-full shrink-0 ${currColor.dotClass}`} />
                                  <span>{currStage.label}</span>
                                  <ChevronDown
                                    className={`w-3.5 h-3.5 opacity-75 transition-transform ${
                                      headerStageMenuOpen ? 'rotate-180' : ''
                                    }`}
                                  />
                                </button>

                                {headerStageMenuOpen && (
                                  <div className="absolute left-0 top-full mt-1.5 w-60 rounded-xl ui-float p-1.5 z-40 space-y-0.5">
                                    <div className="px-2.5 py-1 text-xs font-medium text-[#94A3B8]">
                                      切换客户跟进阶段
                                    </div>
                                    <div className="max-h-64 overflow-y-auto space-y-0.5">
                                      {stageDict.map((st) => {
                                        const cm = getColorMeta(st.color);
                                        const isCurrent = currStage.key === st.key;
                                        return (
                                          <button
                                            key={st.key}
                                            type="button"
                                            onClick={() => handleStageChange(st.key)}
                                            className={`w-full h-8.5 px-2.5 rounded-lg text-xs flex items-center justify-between gap-2 transition-colors ${
                                              isCurrent
                                                ? 'bg-[#EFF6FF] dark:bg-[#1E3A8A]/35 text-[#2563EB] dark:text-[#60A5FA] font-semibold'
                                                : 'text-[#334155] dark:text-[#CBD5E1] hover:bg-[#F8FAFC] dark:hover:bg-[#192234]'
                                            }`}
                                          >
                                            <span className="flex items-center gap-2 min-w-0">
                                              <span className={`w-2 h-2 rounded-full shrink-0 ${cm.dotClass}`} />
                                              <span className="truncate">{st.label}</span>
                                            </span>
                                            <span className="flex items-center gap-1.5 shrink-0">
                                              {st.category !== 'active' && (
                                                <span className="px-1.5 py-0 rounded bg-[#F1F5F9] dark:bg-[#1E293B] text-xs text-[#64748B] dark:text-[#94A3B8] font-normal">
                                                  {STAGE_CATEGORY_META[st.category].shortLabel}
                                                </span>
                                              )}
                                              {isCurrent && (
                                                <Check className="w-3.5 h-3.5 text-[#2563EB] dark:text-[#60A5FA]" />
                                              )}
                                            </span>
                                          </button>
                                        );
                                      })}
                                    </div>
                                    {user?.role === 'admin' && (
                                      <>
                                        <div className="my-1 border-t border-[#F1F5F9] dark:border-[#222B3C]" />
                                        <button
                                          type="button"
                                          onClick={() => {
                                            setHeaderStageMenuOpen(false);
                                            openDictModal('stages');
                                          }}
                                          className="w-full h-8 px-2.5 rounded-lg text-xs font-medium text-[#64748B] hover:text-[#2563EB] hover:bg-[#F8FAFC] dark:hover:bg-[#192234] flex items-center gap-1.5 transition-colors"
                                        >
                                          <Settings2 className="w-3.5 h-3.5" />
                                          <span>自定义跟进阶段字典...</span>
                                        </button>
                                      </>
                                    )}
                                  </div>
                                )}
                              </div>
                            </div>
                          );
                        })()
                      ) : (
                        <div className="flex items-center gap-1.5">
                          <span
                            title="进线会话默认仅展示在统一收件箱，不自动建立正式客户档案"
                            className="h-7 px-2 rounded-lg border border-dashed border-[#CBD5E1] dark:border-[#2A3548] text-xs text-[#64748B] dark:text-[#94A3B8] inline-flex items-center"
                          >
                            未建档访客
                          </span>
                          <button
                            type="button"
                            onClick={openEnrollModal}
                            className="h-7 px-2.5 rounded-lg bg-[#2563EB] hover:bg-[#1D4ED8] text-white text-xs font-semibold inline-flex items-center gap-1 transition-colors shadow-xs"
                            title="将该会话访客正式建档入驻客户资产 CRM 并开启阶段跟进"
                          >
                            <UserPlus className="w-3.5 h-3.5" />
                            <span>+ 建档入库</span>
                          </button>
                        </div>
                      )}
                    </>
                  )}

                  {activeContact.primary_phone && (
                    <button
                      type="button"
                      onClick={() => copyText(activeContact.primary_phone, '客户号码')}
                      className="hidden xl:inline-flex items-center gap-1 px-1.5 py-0.5 rounded bg-[#F1F5F9] hover:bg-[#E2E8F0] dark:bg-[#1E293B] dark:hover:bg-[#28354C] font-mono text-xs text-[#475569] dark:text-[#CBD5E1] transition-colors whitespace-nowrap"
                      title="点击复制号码"
                    >
                      <span>{activeContact.primary_phone}</span>
                      <Copy className="w-3 h-3 opacity-60" />
                    </button>
                  )}
                </div>
              </div>

              {/* 顶栏右侧轻量开关：双语互译 / AI 托管 / 置顶 / 资料栏折叠 */}
              <div className="flex items-center gap-2 shrink-0">
                <button
                  type="button"
                  onClick={() => setShowTranslations((v) => !v)}
                  title={showTranslations ? '点击隐藏消息流双语译文' : '点击显示消息流双语译文'}
                  className={`h-8 px-2.5 rounded-lg border text-xs font-medium inline-flex items-center gap-1.5 transition-colors ${
                    showTranslations
                      ? 'border-emerald-300 bg-emerald-50 text-emerald-700 dark:bg-emerald-950/45 dark:border-emerald-800 dark:text-emerald-300'
                      : 'border-[#CBD5E1]/90 dark:border-[#2A3548] bg-white dark:bg-[#161E2E] text-[#64748B] dark:text-[#94A3B8]'
                  }`}
                >
                  <span
                    className={`w-2 h-2 rounded-full ${
                      showTranslations ? 'bg-emerald-500' : 'bg-slate-400'
                    }`}
                  />
                  <span>双语互译</span>
                </button>

                <button
                  type="button"
                  onClick={handleToggleAITakeover}
                  className={`h-8 px-2.5 rounded-lg border text-xs font-medium inline-flex items-center gap-1.5 transition-colors ${
                    activeContact.ai_takeover
                      ? 'border-emerald-300 bg-emerald-50 text-emerald-700 dark:bg-emerald-950/50 dark:border-emerald-700 dark:text-emerald-300 font-semibold'
                      : 'border-[#CBD5E1]/90 dark:border-[#2A3548] bg-white dark:bg-[#161E2E] text-[#334155] dark:text-[#CBD5E1] hover:border-[#2563EB] hover:text-[#2563EB]'
                  }`}
                  title="切换 AI 自动托管应答状态"
                >
                  <span
                    className={`w-2 h-2 rounded-full ${
                      activeContact.ai_takeover ? 'bg-emerald-500' : 'bg-slate-400'
                    }`}
                  />
                  <span>{activeContact.ai_takeover ? 'AI 托管中' : 'AI 托管'}</span>
                </button>

                <button
                  type="button"
                  onClick={handleTogglePin}
                  title={activeContact.is_pinned ? '取消置顶会话' : '置顶会话'}
                  className={`h-8 w-8 rounded-lg border flex items-center justify-center transition-colors ${
                    activeContact.is_pinned
                      ? 'border-[#93C5FD] bg-[#EFF6FF] text-[#2563EB] dark:border-[#1E40AF] dark:bg-[#1E3A8A]/40 dark:text-[#60A5FA]'
                      : 'border-[#CBD5E1]/90 dark:border-[#2A3548] bg-white dark:bg-[#161E2E] text-[#64748B] hover:text-[#0F172A] dark:hover:text-white'
                  }`}
                >
                  <Pin className="w-4 h-4" />
                </button>

                <button
                  type="button"
                  onClick={toggleCopilot}
                  title={copilotOpen ? '收起 AI 业务助理侧栏' : '展开并排 AI 业务助理（不遮挡聊天）'}
                  className={`h-8 px-2.5 rounded-lg border text-xs font-medium inline-flex items-center gap-1.5 transition-colors ${
                    copilotOpen
                      ? 'border-[#2563EB] bg-[#2563EB] text-white shadow-sm'
                      : 'border-[#BFDBFE] bg-[#EFF6FF]/90 text-[#2563EB] dark:border-[#1E40AF] dark:bg-[#1E3A8A]/40 dark:text-[#93C5FD] hover:bg-[#DBEAFE] dark:hover:bg-[#1E3A8A]/60'
                  }`}
                >
                  <Bot className="w-3.5 h-3.5" />
                  <span>AI 助理</span>
                </button>

                <button
                  type="button"
                  onClick={toggleProfileDrawer}
                  title={profileDrawerOpen ? '收起右侧客户资料栏' : '展开右侧客户资料栏'}
                  className={`h-8 w-8 rounded-lg border flex items-center justify-center transition-colors ${
                    profileDrawerOpen
                      ? 'border-[#CBD5E1]/90 dark:border-[#2A3548] bg-white dark:bg-[#161E2E] text-[#475569] dark:text-[#CBD5E1] hover:text-[#0F172A]'
                      : 'border-[#BFDBFE] bg-[#EFF6FF] text-[#2563EB] dark:border-[#1E40AF] dark:bg-[#1E3A8A]/40 dark:text-[#60A5FA]'
                  }`}
                >
                  {profileDrawerOpen ? (
                    <PanelRightClose className="w-4 h-4" />
                  ) : (
                    <PanelRightOpen className="w-4 h-4" />
                  )}
                </button>
              </div>
            </header>

            {/* 下方分栏：栏 3（对话流 + 门禁/双模输入舱） & 栏 4（手风琴资料栏） */}
            <div className="flex-1 min-h-0 flex overflow-hidden">
              {/* 栏 3：主对话区 */}
              <div
                onDragEnter={(e) => {
                  if (!hasDraggedFiles(e.dataTransfer)) return;
                  e.preventDefault();
                  dragDepthRef.current += 1;
                  if (canDropFile) {
                    setIsDraggingFile(true);
                  }
                }}
                onDragOver={(e) => {
                  if (!hasDraggedFiles(e.dataTransfer)) return;
                  e.preventDefault();
                  e.dataTransfer.dropEffect = canDropFile ? 'copy' : 'none';
                  if (canDropFile && dragDepthRef.current === 0) {
                    dragDepthRef.current = 1;
                  }
                  if (canDropFile && !isDraggingFile) {
                    setIsDraggingFile(true);
                  }
                }}
                onDragLeave={(e) => {
                  if (!hasDraggedFiles(e.dataTransfer)) return;
                  e.preventDefault();
                  dragDepthRef.current = Math.max(0, dragDepthRef.current - 1);
                  const next = e.relatedTarget as Node | null;
                  if (next && !e.currentTarget.contains(next)) {
                    dragDepthRef.current = 0;
                    setIsDraggingFile(false);
                    return;
                  }
                  const rect = e.currentTarget.getBoundingClientRect();
                  if (
                    e.clientX <= rect.left ||
                    e.clientX >= rect.right ||
                    e.clientY <= rect.top ||
                    e.clientY >= rect.bottom ||
                    dragDepthRef.current === 0
                  ) {
                    dragDepthRef.current = 0;
                    setIsDraggingFile(false);
                  }
                }}
                onDrop={handleDropOnChat}
                className="relative flex-1 flex flex-col bg-[#F6F8FB] dark:bg-[#0D121D] min-w-0"
              >
                {isDraggingFile && (
                  <div className="absolute inset-3 z-30 rounded-2xl border-2 border-dashed border-[#2563EB] bg-[#EFF6FF]/90 dark:bg-[#16243E]/90 backdrop-blur-[2px] flex flex-col items-center justify-center gap-2 pointer-events-none">
                    <UploadCloud className="w-9 h-9 text-[#2563EB] dark:text-[#60A5FA]" />
                    <div className="text-sm font-semibold text-[#1E3A8A] dark:text-[#93C5FD]">
                      松开鼠标即可添加聊天附件
                    </div>
                    <div className="text-xs text-[#64748B]">
                      支持图片、视频、音频及任意格式文件（单文件最大 100MB）
                    </div>
                  </div>
                )}

                {/* AI 托管激活提示条 */}
                {activeContact.ai_takeover && (
                  <div className="px-4 py-1.5 bg-emerald-50/90 dark:bg-emerald-950/35 border-b border-emerald-200 dark:border-emerald-800/60 text-xs text-emerald-700 dark:text-emerald-300 flex items-center justify-between gap-3 shrink-0">
                    <span className="flex items-center gap-2 font-medium">
                      <span className="w-2 h-2 rounded-full bg-emerald-500 animate-pulse" />
                      <span>AI 自动托管应答中 · 买家发来新消息将结合知识库自动多语种回复（人工介入回复后自动切回人工）</span>
                    </span>
                    <button
                      type="button"
                      onClick={handleToggleAITakeover}
                      className="px-2 py-0.5 rounded bg-white dark:bg-[#121826] border border-emerald-300 dark:border-emerald-700 text-xs font-semibold hover:opacity-85 shrink-0"
                    >
                      切回人工接管
                    </button>
                  </div>
                )}

                {/* 聊天消息 + 内部备注 + 系统事件时间轴 */}
                <div
                  ref={timelineScrollRef}
                  onScroll={handleTimelineScroll}
                  className="flex-1 overflow-y-auto px-5 py-5"
                >
                  <div className="max-w-[780px] mx-auto w-full">
                    {historySyncMeta && (
                      <div className="flex items-center justify-center mb-4">
                        {historySyncMeta.supported && historySyncMeta.has_anchor ? (
                          historyExhaustedMap[activeContact.id] ? (
                            <div className="inline-flex items-center gap-2 px-3 py-1 rounded-full bg-white/80 dark:bg-[#121826]/80 border border-[#E2E8F0] dark:border-[#1E293B] text-[11px] text-[#64748B] dark:text-[#94A3B8]">
                              <span>已加载手机端可同步的全部历史消息</span>
                              <button
                                type="button"
                                disabled={syncingOlderHistory}
                                onClick={() => void handleSyncOlderHistory(true)}
                                className="text-[#2563EB] dark:text-[#60A5FA] hover:underline font-medium disabled:opacity-50"
                              >
                                重新检查
                              </button>
                            </div>
                          ) : (
                            <button
                              type="button"
                              disabled={syncingOlderHistory}
                              onClick={() => void handleSyncOlderHistory(false)}
                              className="inline-flex items-center gap-1.5 px-3.5 py-1.5 rounded-full bg-white dark:bg-[#121826] border border-[#E2E8F0] dark:border-[#1E293B] text-xs font-medium text-[#475569] dark:text-[#CBD5E1] hover:border-[#2563EB]/50 hover:text-[#2563EB] dark:hover:text-[#60A5FA] shadow-xs transition-colors disabled:opacity-60"
                            >
                              {syncingOlderHistory ? (
                                <Loader2 className="w-3.5 h-3.5 animate-spin text-[#2563EB]" />
                              ) : (
                                <History className="w-3.5 h-3.5 text-[#2563EB] dark:text-[#60A5FA]" />
                              )}
                              <span>
                                {syncingOlderHistory ? '正在从手机同步更早消息...' : '从手机加载更早消息'}
                              </span>
                            </button>
                          )
                        ) : historySyncMeta.supported && !historySyncMeta.has_anchor && messages.length === 0 ? (
                          <span className="px-3 py-1 rounded-full bg-white/75 dark:bg-[#121826]/75 border border-[#E2E8F0] dark:border-[#1E293B] text-[11px] text-[#64748B] dark:text-[#94A3B8]">
                            该会话暂无锚点消息 · 待产生新消息后可向前拉取更早历史
                          </span>
                        ) : !historySyncMeta.supported && historySyncMeta.reason ? (
                          <span className="px-3 py-1 rounded-full bg-white/75 dark:bg-[#121826]/75 border border-[#E2E8F0] dark:border-[#1E293B] text-[11px] text-[#64748B] dark:text-[#94A3B8]">
                            {historySyncMeta.reason}
                          </span>
                        ) : null}
                      </div>
                    )}
                    {timelineEntries.map((entry, idx) => {
                      const prevEntry = idx > 0 ? timelineEntries[idx - 1] : null;
                      const currDayKey = getCalendarDayKey(entry.iso);
                      const prevDayKey = prevEntry ? getCalendarDayKey(prevEntry.iso) : '';
                      const showDateDivider = currDayKey !== '' && currDayKey !== prevDayKey;

                      let bodyNode: React.ReactNode = null;
                      let showChannelDivider = false;
                      let channelLabel = '';
                      let spacingClass = idx === 0 ? '' : 'mt-4';

                      if (entry.kind === 'followup') {
                        const fu = entry.fu;
                        if (fu.entry_type === 'system') {
                          const isHandoffNotice = fu.content.includes('AI 自动托管请求人工介入');
                          bodyNode = isHandoffNotice ? (
                            <div className="max-w-xl mx-auto my-2 rounded-xl border border-amber-300/90 dark:border-amber-800/70 bg-amber-50/90 dark:bg-amber-950/35 px-3.5 py-2 flex items-center justify-between gap-3 flex-wrap shadow-sm">
                              <div className="flex items-start gap-2 min-w-0 flex-1 text-xs text-amber-900 dark:text-amber-200 leading-relaxed">
                                <AlertCircle className="w-4 h-4 shrink-0 mt-0.5 text-amber-600 dark:text-amber-400" />
                                <span>
                                  {fu.content} ·{' '}
                                  <span className="opacity-75 font-mono">
                                    {formatFollowUpTime(fu.created_at)}
                                  </span>
                                </span>
                              </div>
                              <button
                                type="button"
                                onClick={() =>
                                  triggerCopilotPrompt(
                                    `当前客户「${activeContact.display_name}」触发了转人工（${fu.content}）。请先读取客户最近消息并检索企业知识库，然后调用 prepare_or_send_reply 为我拟定一版专业、得体、遵守风控底线的双语应对回复草稿。`
                                  )
                                }
                                className="px-2.5 py-1 rounded-lg bg-amber-600 hover:bg-amber-700 text-white text-[11px] font-semibold inline-flex items-center gap-1 shrink-0 transition-colors"
                              >
                                <Sparkles className="w-3 h-3" />
                                <span>AI 拟定应对回复</span>
                              </button>
                            </div>
                          ) : (
                            <div className="flex items-center justify-center my-1.5 select-none">
                              <span className="px-3 py-0.5 rounded-full bg-[#EFF6FF] dark:bg-[#1E3A8A]/30 border border-[#BFDBFE]/80 dark:border-[#1E40AF]/60 text-xs text-[#2563EB] dark:text-[#93C5FD] font-medium">
                                {fu.content} · {formatFollowUpTime(fu.created_at)}
                              </span>
                            </div>
                          );
                        } else {
                          const optWhisper = entry.optimisticWhisper;
                          const isWhisperSending = optWhisper?.status === 'sending';
                          const isWhisperFailed = optWhisper?.status === 'failed';
                          const isManualNote = fu.entry_type === 'manual';
                          bodyNode = (
                            <div
                              className={`max-w-xl mx-auto w-full rounded-xl border px-3.5 py-2.5 space-y-1.5 shadow-sm transition-colors ${
                                isWhisperFailed
                                  ? 'border-rose-300/90 dark:border-rose-800/80 bg-rose-50/95 dark:bg-rose-950/40'
                                  : isManualNote
                                  ? `border-[#93C5FD]/90 dark:border-[#1E40AF]/80 bg-[#EFF6FF]/80 dark:bg-[#1E3A8A]/25 ${
                                      isWhisperSending ? 'opacity-90' : ''
                                    }`
                                  : `border-amber-300/80 dark:border-amber-800/70 bg-amber-50/90 dark:bg-amber-950/35 ${
                                      isWhisperSending ? 'opacity-90' : ''
                                    }`
                              }`}
                            >
                              <div
                                className={`flex items-center justify-between gap-2 text-xs font-semibold ${
                                  isWhisperFailed
                                    ? 'text-rose-700 dark:text-rose-300'
                                    : isManualNote
                                    ? 'text-[#1D4ED8] dark:text-[#93C5FD]'
                                    : 'text-amber-800 dark:text-amber-300'
                                }`}
                              >
                                <span className="inline-flex items-center gap-1.5">
                                  {isWhisperFailed ? (
                                    <AlertCircle className="w-3.5 h-3.5 shrink-0" />
                                  ) : isManualNote ? (
                                    <FileText className="w-3.5 h-3.5 shrink-0" />
                                  ) : (
                                    <Lock className="w-3.5 h-3.5 shrink-0" />
                                  )}
                                  <span>
                                    {isWhisperFailed
                                      ? isManualNote
                                        ? '跟进小记写入失败（未保存）'
                                        : '内部批注写入失败（未保存）'
                                      : isManualNote
                                      ? `跟进小记 · ${fu.author_name || '业务坐席'}（内部跟进流水，未发送给客户）`
                                      : `内部批注 · ${fu.author_name || '团队成员'}（仅内部团队可见，未发送给客户）`}
                                  </span>
                                </span>
                                <span className="font-mono text-xs opacity-80 shrink-0 inline-flex items-center gap-1">
                                  {isWhisperSending ? (
                                    <>
                                      <Loader2 className="w-3 h-3 animate-spin" />
                                      <span>写入中...</span>
                                    </>
                                  ) : (
                                    formatFollowUpTime(fu.created_at)
                                  )}
                                </span>
                              </div>
                              <p className="text-xs leading-relaxed text-[#334155] dark:text-[#E2E8F0] whitespace-pre-wrap break-words">
                                {fu.content}
                              </p>
                              {isWhisperFailed && (
                                <div className="flex flex-wrap items-center justify-between gap-2 pt-1.5 border-t border-rose-200/80 dark:border-rose-900/60 text-xs">
                                  <span className="text-rose-600 dark:text-rose-300 truncate max-w-[320px]">
                                    {optWhisper.errorReason || '写入失败，请重试'}
                                  </span>
                                  <div className="flex items-center gap-2 shrink-0">
                                    <button
                                      type="button"
                                      onClick={() => handleRetryOptimisticWhisper(fu.id)}
                                      className="inline-flex items-center gap-1 px-2 py-0.5 rounded bg-rose-600 hover:bg-rose-700 text-white font-medium transition-colors"
                                    >
                                      <RotateCcw className="w-3 h-3" />
                                      <span>重试</span>
                                    </button>
                                    <button
                                      type="button"
                                      onClick={() => handleReEditOptimisticWhisper(fu.id)}
                                      className="px-2 py-0.5 rounded border border-rose-300 dark:border-rose-700 text-rose-700 dark:text-rose-200 hover:bg-rose-100/70 dark:hover:bg-rose-900/40 font-medium transition-colors"
                                    >
                                      重新编辑
                                    </button>
                                    <button
                                      type="button"
                                      onClick={() => handleDismissOptimisticWhisper(fu.id)}
                                      className="px-1.5 py-0.5 text-[#64748B] hover:text-rose-700 dark:text-[#94A3B8] dark:hover:text-rose-300 transition-colors"
                                    >
                                      移除
                                    </button>
                                  </div>
                                </div>
                              )}
                            </div>
                          );
                        }
                      } else {
                        const m = entry.msg;
                        const prevMsg =
                          prevEntry?.kind === 'message' ? prevEntry.msg : null;
                        const isSpecial = m.ack_status === 'blocked' || m.is_revoked;
                        const prevSpecial = prevMsg
                          ? prevMsg.ack_status === 'blocked' || prevMsg.is_revoked
                          : true;

                        showChannelDivider =
                          !isSpecial &&
                          (prevMsg === null ||
                            showDateDivider ||
                            prevMsg.channel_id !== m.channel_id);
                        channelLabel = m.channel_name || `通道 #${m.channel_id}`;

                        const withinGroupWindow =
                          !showDateDivider &&
                          !showChannelDivider &&
                          !isSpecial &&
                          !prevSpecial &&
                          prevMsg !== null &&
                          prevMsg.direction === m.direction &&
                          prevMsg.channel_id === m.channel_id &&
                          prevMsg.source === m.source &&
                          prevMsg.sender_user_id === m.sender_user_id &&
                          (prevMsg.sender_jid || '') === (m.sender_jid || '') &&
                          (prevMsg.participant_name || '') === (m.participant_name || '') &&
                          Math.abs(
                            new Date(m.sent_at).getTime() - new Date(prevMsg.sent_at).getTime()
                          ) <=
                            3 * 60 * 1000;

                        spacingClass = idx === 0 ? '' : withinGroupWindow ? 'mt-2.5' : 'mt-4';

                        const timeShort = new Date(m.sent_at).toLocaleTimeString('zh-CN', {
                          hour: '2-digit',
                          minute: '2-digit',
                        });

                        const effectiveTrans = adhocTranslations[m.id] || m.translated_text;
                        const isTransVisible =
                          showTranslations && Boolean(effectiveTrans) && !hiddenTransMsgIds[m.id];

                        const msgReactions = m.reactions || [];
                        const myReactionEmoji =
                          msgReactions.find((r) => r.actor_key === 'self' || r.from_me)?.emoji || '';
                        const reactionGroups: {
                          emoji: string;
                          count: number;
                          hasSelf: boolean;
                          actors: string[];
                        }[] = [];
                        if (msgReactions.length > 0) {
                          const groupMap = new Map<
                            string,
                            { emoji: string; count: number; hasSelf: boolean; actors: string[] }
                          >();
                          for (const r of msgReactions) {
                            if (!r.emoji) continue;
                            const isSelf = r.actor_key === 'self' || r.from_me;
                            const label = isSelf
                              ? r.actor_name
                                ? `${r.actor_name}(我方)`
                                : '我方'
                              : r.actor_name || '对方';
                            const existing = groupMap.get(r.emoji);
                            if (existing) {
                              existing.count += 1;
                              if (isSelf) existing.hasSelf = true;
                              existing.actors.push(label);
                            } else {
                              const entryGroup = {
                                emoji: r.emoji,
                                count: 1,
                                hasSelf: isSelf,
                                actors: [label],
                              };
                              groupMap.set(r.emoji, entryGroup);
                              reactionGroups.push(entryGroup);
                            }
                          }
                        }
                        const canReact = m.id > 0 && !isSpecial && Boolean(m.wa_msg_id);
                        const isBorderlessSticker =
                          m.msg_type === 'sticker' &&
                          Boolean(m.media_url) &&
                          !mediaLoadFailedIds[m.id];

                        const reactionPillsNode =
                          reactionGroups.length > 0 ? (
                            <div
                              className={`relative z-10 flex flex-wrap items-center gap-1 ${
                                isBorderlessSticker
                                  ? 'mt-1'
                                  : m.direction === 'out'
                                  ? '-mt-2 mr-3 justify-end'
                                  : '-mt-2 ml-3'
                              }`}
                            >
                              {reactionGroups.map((rg) => (
                                <button
                                  key={rg.emoji}
                                  type="button"
                                  disabled={!canReact}
                                  onClick={() =>
                                    canReact && void handleToggleMessageReaction(m, rg.emoji)
                                  }
                                  title={`${rg.actors.join('、')} 回应了 ${rg.emoji}${
                                    canReact
                                      ? rg.hasSelf
                                        ? '（点击取消我方回应）'
                                        : '（点击一起回应）'
                                      : ''
                                  }`}
                                  className={`inline-flex items-center gap-1 px-1.5 py-0.5 rounded-full text-xs leading-none shadow-sm border transition-all ${
                                    rg.hasSelf
                                      ? 'bg-[#EFF6FF] dark:bg-[#1E3A8A]/70 border-[#93C5FD] dark:border-[#3B82F6] text-[#1D4ED8] dark:text-[#DBEAFE]'
                                      : 'bg-white dark:bg-[#1B253A] border-[#E2E8F0] dark:border-[#2E3C57] text-[#334155] dark:text-[#E2E8F0] hover:border-[#CBD5E1] dark:hover:border-[#475569]'
                                  }`}
                                >
                                  <span className="text-[13px] leading-none">{rg.emoji}</span>
                                  {rg.count > 1 && (
                                    <span className="font-mono text-[10.5px] font-semibold">
                                      {rg.count}
                                    </span>
                                  )}
                                </button>
                              ))}
                            </div>
                          ) : null;

                        const hoverBar = (
                          <div
                            className={`${
                              reactionPickerMsgId === m.id
                                ? 'opacity-100'
                                : 'opacity-0 group-hover/msg:opacity-100 focus-within:opacity-100'
                            } transition-opacity inline-flex items-center gap-0.5 px-1.5 py-0.5 rounded-full border border-[#E2E8F0] dark:border-[#2A3548] bg-white dark:bg-[#192234] shadow-md shrink-0`}
                          >
                            {canReact && (
                              <>
                                {QUICK_REACTION_EMOJIS.map((emoji) => {
                                  const selected = myReactionEmoji === emoji;
                                  return (
                                    <button
                                      key={emoji}
                                      type="button"
                                      onClick={() => void handleToggleMessageReaction(m, emoji)}
                                      title={selected ? `取消 ${emoji} 回应` : `用 ${emoji} 回应`}
                                      className={`w-6 h-6 rounded-full text-[14px] leading-none flex items-center justify-center transition-transform hover:scale-125 ${
                                        selected
                                          ? 'bg-[#EFF6FF] dark:bg-[#1E3A8A]/60 ring-1 ring-[#2563EB]/40'
                                          : 'hover:bg-[#F1F5F9] dark:hover:bg-[#243047]'
                                      }`}
                                    >
                                      {emoji}
                                    </button>
                                  );
                                })}
                                <button
                                  type="button"
                                  onMouseDown={(e) => e.stopPropagation()}
                                  onClick={() =>
                                    setReactionPickerMsgId((prev) => (prev === m.id ? null : m.id))
                                  }
                                  title="选择更多表情回应"
                                  className={`w-6 h-6 rounded-full inline-flex items-center justify-center transition-colors ${
                                    reactionPickerMsgId === m.id
                                      ? 'bg-[#EFF6FF] text-[#2563EB] dark:bg-[#1E3A8A]/60 dark:text-[#93C5FD]'
                                      : 'text-[#64748B] dark:text-[#94A3B8] hover:bg-[#F1F5F9] dark:hover:bg-[#243047]'
                                  }`}
                                >
                                  <SmilePlus className="w-3.5 h-3.5" />
                                </button>
                                <span className="w-px h-3.5 bg-[#E2E8F0] dark:bg-[#2A3548] mx-0.5" />
                              </>
                            )}
                            <button
                              type="button"
                              onClick={() => handleQuoteBubble(m)}
                              title="引用回复"
                              className="px-1.5 py-0.5 rounded-full hover:bg-[#F1F5F9] dark:hover:bg-[#243047] text-xs text-[#334155] dark:text-[#CBD5E1] inline-flex items-center gap-0.5"
                            >
                              <Quote className="w-3 h-3" />
                              <span>引用</span>
                            </button>
                            <button
                              type="button"
                              disabled={Boolean(translatingMsgIds[m.id])}
                              onClick={() => handleToggleBubbleTranslation(m)}
                              title={isTransVisible ? '隐藏译文' : '显示 / 生成译文'}
                              className="px-1.5 py-0.5 rounded-full hover:bg-[#F1F5F9] dark:hover:bg-[#243047] text-xs text-[#334155] dark:text-[#CBD5E1]"
                            >
                              {translatingMsgIds[m.id]
                                ? '译...'
                                : isTransVisible
                                ? '隐译'
                                : '译文'}
                            </button>
                            <button
                              type="button"
                              onClick={() => handleExcerptToNotes(m)}
                              title="一键摘录到右栏固定备注"
                              className="px-1.5 py-0.5 rounded-full hover:bg-[#EFF6FF] dark:hover:bg-[#1E3A8A]/40 text-xs font-medium text-[#2563EB] dark:text-[#60A5FA] inline-flex items-center gap-0.5"
                            >
                              <BookmarkPlus className="w-3 h-3" />
                              <span>摘录备注</span>
                            </button>
                            <button
                              type="button"
                              onClick={() => copyText(m.content, '消息原文')}
                              title="复制原文"
                              className="px-1.5 py-0.5 rounded-full hover:bg-[#F1F5F9] dark:hover:bg-[#243047] text-xs text-[#64748B] dark:text-[#94A3B8]"
                            >
                              复制
                            </button>
                          </div>
                        );

                        if (m.ack_status === 'blocked') {
                          bodyNode = (
                            <div className="max-w-xl ml-auto w-full rounded-xl border border-rose-200 dark:border-rose-900/70 bg-rose-50/90 dark:bg-rose-950/35 p-4 space-y-2 shadow-sm">
                              <div className="flex items-center justify-between gap-2 text-xs text-rose-700 dark:text-rose-300 font-semibold">
                                <span className="flex items-center gap-1.5">
                                  <Ban className="w-4 h-4 shrink-0" />
                                  <span>
                                    Sealo Shield 已事前拦截违规发信 · 操作人：
                                    {m.sender_name || '坐席'}
                                  </span>
                                </span>
                                <div className="flex items-center gap-2 shrink-0">
                                  <span className="font-mono text-xs opacity-80">{timeShort}</span>
                                  {m.id < 0 && (
                                    <button
                                      type="button"
                                      onClick={() => handleDismissOptimisticMsg(m.id)}
                                      className="text-xs font-normal text-rose-600/80 hover:text-rose-800 dark:text-rose-300/80 dark:hover:text-rose-200 underline-offset-2 hover:underline"
                                    >
                                      移除
                                    </button>
                                  )}
                                </div>
                              </div>
                              <div className="text-[13.5px] text-[#0F172A] dark:text-[#F1F5F9] bg-white/85 dark:bg-black/25 rounded-lg px-3 py-2 border border-rose-200/70 dark:border-rose-900/50 break-words">
                                {m.content}
                              </div>
                              {entry.optimistic?.errorReason && (
                                <div className="text-xs text-rose-600 dark:text-rose-300">
                                  {entry.optimistic.errorReason}
                                </div>
                              )}
                            </div>
                          );
                        } else if (m.is_revoked) {
                          bodyNode = (
                            <div className="max-w-xl mx-auto w-full rounded-xl border border-amber-200 dark:border-amber-900/60 bg-amber-50/85 dark:bg-amber-950/30 p-4 space-y-2 shadow-sm">
                              <div className="flex items-center justify-between gap-2 text-xs text-amber-800 dark:text-amber-300 font-semibold">
                                <span className="flex items-center gap-1.5">
                                  <ShieldAlert className="w-4 h-4 shrink-0 text-rose-600" />
                                  <span>
                                    防撤回黑匣子固证 · 手机端已执行撤回 ({m.channel_name})
                                  </span>
                                </span>
                                <span className="font-mono text-xs">{timeShort}</span>
                              </div>
                              <div className="text-[13.5px] text-[#334155] dark:text-[#CBD5E1] line-through bg-white/80 dark:bg-black/20 rounded-lg px-3 py-2 break-words">
                                {m.content}
                              </div>
                              <div className="text-xs text-rose-600 dark:text-rose-400 font-medium">
                                服务端已永久锁定撤回前原文，员工无法抹除取证记录
                              </div>
                            </div>
                          );
                        } else if (m.direction !== 'out') {
                          const hasMedia =
                            !!m.media_url &&
                            (m.msg_type === 'image' ||
                              m.msg_type === 'video' ||
                              m.msg_type === 'audio' ||
                              m.msg_type === 'document' ||
                              m.msg_type === 'sticker');
                          const isGroupInbound = Boolean(activeContact.is_group || m.participant_name);
                          const participantLabel =
                            m.participant_name || m.sender_phone || '群成员';
                          const showParticipantPhone =
                            Boolean(m.sender_phone) && m.sender_phone !== participantLabel;
                          bodyNode = (
                            <div className="flex items-start gap-3 max-w-[92%] group/msg">
                              {withinGroupWindow ? (
                                <div className="w-8 shrink-0" />
                              ) : (
                                <Avatar
                                  name={isGroupInbound ? participantLabel : activeContact.display_name}
                                  src={
                                    isGroupInbound
                                      ? undefined
                                      : buildMediaURL(activeContact.avatar_url)
                                  }
                                  size="sm"
                                />
                              )}
                              <div className="flex-1 min-w-0 relative">
                                {reactionPickerMsgId === m.id && (
                                  <EmojiPickerPopover
                                    title="选择消息回应表情"
                                    onSelect={(emoji) => void handleToggleMessageReaction(m, emoji)}
                                    className={`absolute left-0 ${
                                      idx < 2 ? 'top-full mt-2' : 'bottom-full mb-2'
                                    }`}
                                  />
                                )}
                                <div className="flex items-center gap-2 max-w-full">
                                  <div className="inline-flex flex-col items-start max-w-[540px]">
                                    <div
                                      className={`inline-block max-w-full ${
                                        isBorderlessSticker
                                          ? 'bg-transparent border-0 shadow-none p-0.5'
                                          : `rounded-2xl ${
                                              withinGroupWindow ? '' : 'rounded-tl-sm'
                                            } bg-white dark:bg-[#172033] border border-[#E2E8F0] dark:border-[#26334D] shadow-[0_1px_2px_rgba(15,23,42,0.04)] overflow-hidden`
                                      }`}
                                    >
                                      {isGroupInbound && !withinGroupWindow && (
                                        <div
                                          className={
                                            isBorderlessSticker
                                              ? 'mb-1 px-2.5 py-1 rounded-lg bg-white/90 dark:bg-[#172033]/90 border border-[#E2E8F0] dark:border-[#26334D] inline-flex items-center gap-2 text-xs'
                                              : 'px-4 pt-2 pb-0.5 flex items-center gap-2 text-xs'
                                          }
                                        >
                                          <span className="font-semibold text-violet-700 dark:text-violet-300 truncate max-w-[220px]">
                                            {participantLabel}
                                          </span>
                                          {showParticipantPhone && (
                                            <span className="font-mono text-[11px] text-[#64748B] dark:text-[#94A3B8]">
                                              {m.sender_phone}
                                            </span>
                                          )}
                                        </div>
                                      )}
                                      {m.quote_preview && (
                                        <div
                                          className={
                                            isBorderlessSticker
                                              ? 'mb-1 px-2.5 py-1 rounded-lg bg-[#F1F5F9] dark:bg-[#111927] border-l-2 border-[#2563EB] text-xs text-[#64748B] dark:text-[#94A3B8] truncate max-w-[300px]'
                                              : 'mx-3.5 mt-2.5 px-2.5 py-1 rounded-lg bg-[#F1F5F9] dark:bg-[#111927] border-l-2 border-[#2563EB] text-xs text-[#64748B] dark:text-[#94A3B8] truncate'
                                          }
                                        >
                                          引用：{m.quote_preview}
                                        </div>
                                      )}
                                      <div
                                        className={
                                          isBorderlessSticker
                                            ? 'text-[#0F172A] dark:text-[#F1F5F9]'
                                            : 'px-4 py-2.5 text-[#0F172A] dark:text-[#F1F5F9]'
                                        }
                                      >
                                        {hasMedia
                                          ? renderMediaAttachment(m)
                                          : renderMessageTextWithFold(m.id, m.content)}
                                      </div>
                                      {isTransVisible && effectiveTrans && (
                                        <div className="px-4 py-2 bg-[#F8FAFC] dark:bg-[#121A2A] border-t border-[#E2E8F0] dark:border-[#26334D] text-[13px] leading-relaxed text-[#1D4ED8] dark:text-[#60A5FA] flex items-start gap-2">
                                          <Languages className="w-3.5 h-3.5 shrink-0 mt-1" />
                                          <span className="whitespace-pre-wrap break-words">
                                            {effectiveTrans}
                                          </span>
                                        </div>
                                      )}
                                    </div>
                                    {reactionPillsNode}
                                  </div>

                                  {hoverBar}
                                </div>

                                <div className="flex items-center gap-2 mt-1 text-[11.5px] text-[#94A3B8] dark:text-[#64748B]">
                                  <span className="font-mono">{timeShort}</span>
                                </div>
                              </div>
                            </div>
                          );
                        } else {
                          const opt = entry.optimistic;
                          const isOptSending = opt?.status === 'sending';
                          const isOptFailed = opt?.status === 'failed';
                          const isMobile = m.source === 'mobile_app';
                          const isAI = m.source === 'ai';
                          const hasMedia =
                            !!m.media_url &&
                            (m.msg_type === 'image' ||
                              m.msg_type === 'video' ||
                              m.msg_type === 'audio' ||
                              m.msg_type === 'document' ||
                              m.msg_type === 'sticker');
                          bodyNode = (
                            <div className="flex flex-col items-end max-w-[92%] ml-auto group/msg relative">
                              {reactionPickerMsgId === m.id && (
                                <EmojiPickerPopover
                                  title="选择消息回应表情"
                                  onSelect={(emoji) => void handleToggleMessageReaction(m, emoji)}
                                  className={`absolute right-0 ${
                                    idx < 2 ? 'top-full mt-2' : 'bottom-full mb-2'
                                  }`}
                                />
                              )}
                              <div className="flex items-center justify-end gap-2 max-w-full">
                                {m.id > 0 ? hoverBar : null}

                                <div className="inline-flex flex-col items-end max-w-[540px]">
                                  <div
                                    className={`max-w-full transition-colors ${
                                      isBorderlessSticker && !isOptFailed
                                        ? 'bg-transparent border-0 shadow-none p-0.5'
                                        : `rounded-2xl ${
                                            withinGroupWindow ? '' : 'rounded-tr-sm'
                                          } overflow-hidden shadow-[0_1px_2px_rgba(15,23,42,0.04)] border ${
                                            isOptFailed
                                              ? 'bg-rose-50/90 dark:bg-rose-950/35 border-rose-300 dark:border-rose-800/80 text-[#0F172A] dark:text-[#F1F5F9]'
                                              : isMobile
                                              ? 'bg-[#F3F0FF] dark:bg-[#1E1F3B] border-[#DDD6FE] dark:border-[#39386B] text-[#1E1B4B] dark:text-[#E0E7FF]'
                                              : isAI
                                              ? 'bg-emerald-50 dark:bg-emerald-950/35 border-emerald-200 dark:border-emerald-800/70 text-[#0F172A] dark:text-[#F1F5F9]'
                                              : `bg-[#EAF2FF] dark:bg-[#172846] border-[#BFDBFE]/95 dark:border-[#284373] text-[#0F172A] dark:text-[#F1F5F9] ${
                                                  isOptSending ? 'opacity-90' : ''
                                                }`
                                          }`
                                    }`}
                                  >
                                    {m.quote_preview && (
                                      <div
                                        className={
                                          isBorderlessSticker && !isOptFailed
                                            ? 'mb-1 px-2.5 py-1 rounded-lg bg-white/80 dark:bg-black/25 border-l-2 border-[#2563EB] text-xs text-[#475569] dark:text-[#94A3B8] truncate max-w-[300px]'
                                            : 'mx-3.5 mt-2.5 px-2.5 py-1 rounded-lg bg-white/75 dark:bg-black/20 border-l-2 border-[#2563EB] text-xs text-[#475569] dark:text-[#94A3B8] truncate'
                                        }
                                      >
                                        引用：{m.quote_preview}
                                      </div>
                                    )}
                                    <div className={isBorderlessSticker && !isOptFailed ? '' : 'px-4 py-2.5'}>
                                      {hasMedia
                                        ? renderMediaAttachment(m)
                                        : renderMessageTextWithFold(m.id, m.content)}
                                    </div>
                                    {isTransVisible && effectiveTrans && (
                                      <div
                                        className={`px-4 py-2 border-t text-[12.5px] leading-relaxed flex items-start gap-2 ${
                                          isOptFailed
                                            ? 'border-rose-200/80 dark:border-rose-800/60 bg-white/65 dark:bg-black/20 text-rose-700 dark:text-rose-200'
                                            : isMobile
                                            ? 'border-[#DDD6FE] dark:border-[#39386B] bg-white/60 dark:bg-black/20 text-[#4338CA] dark:text-[#A5B4FC]'
                                            : isAI
                                            ? 'border-emerald-200/80 dark:border-emerald-800/60 bg-white/65 dark:bg-black/20 text-emerald-800 dark:text-emerald-200'
                                            : 'border-[#BFDBFE]/80 dark:border-[#284373] bg-white/65 dark:bg-[#101C33] text-[#334155] dark:text-[#93C5FD]'
                                        }`}
                                      >
                                        <Languages className="w-3.5 h-3.5 shrink-0 mt-0.5 text-[#2563EB] dark:text-[#60A5FA]" />
                                        <span className="whitespace-pre-wrap break-words">
                                          {effectiveTrans}
                                        </span>
                                      </div>
                                    )}
                                  </div>
                                  {reactionPillsNode}
                                </div>
                              </div>

                              <div className="flex flex-wrap items-center justify-end gap-2 mt-1 text-[11.5px] text-[#64748B] dark:text-[#94A3B8]">
                                {isOptFailed ? (
                                  <>
                                    <span className="inline-flex items-center gap-1 text-rose-600 dark:text-rose-400 font-medium max-w-[300px] truncate">
                                      <AlertCircle className="w-3.5 h-3.5 shrink-0" />
                                      <span className="truncate">{opt.errorReason || '发送失败'}</span>
                                    </span>
                                    <div className="inline-flex items-center gap-1.5">
                                      <button
                                        type="button"
                                        onClick={() => handleRetryOptimisticMsg(m.id)}
                                        className="inline-flex items-center gap-1 px-2 py-0.5 rounded bg-rose-600 hover:bg-rose-700 text-white font-medium transition-colors"
                                      >
                                        <RotateCcw className="w-3 h-3" />
                                        <span>重试</span>
                                      </button>
                                      <button
                                        type="button"
                                        onClick={() => handleReEditOptimisticMsg(m.id)}
                                        className="px-2 py-0.5 rounded border border-rose-300 dark:border-rose-700 text-rose-700 dark:text-rose-200 hover:bg-rose-100/70 dark:hover:bg-rose-900/40 font-medium transition-colors"
                                      >
                                        重新编辑
                                      </button>
                                      <button
                                        type="button"
                                        onClick={() => handleDismissOptimisticMsg(m.id)}
                                        className="px-1.5 py-0.5 text-[#64748B] hover:text-rose-700 dark:text-[#94A3B8] dark:hover:text-rose-300 transition-colors"
                                      >
                                        移除
                                      </button>
                                    </div>
                                  </>
                                ) : isOptSending ? (
                                  <>
                                    <span>工作台{m.sender_name ? ` · ${m.sender_name}` : ''}</span>
                                    <span className="inline-flex items-center gap-1 text-[#2563EB] dark:text-[#60A5FA] font-medium">
                                      <Loader2 className="w-3 h-3 animate-spin" />
                                      <span>
                                        {opt.file
                                          ? '上传发送中...'
                                          : opt.autoTrans
                                          ? 'AI 译发中...'
                                          : '发送中...'}
                                      </span>
                                    </span>
                                  </>
                                ) : (
                                  <>
                                    {isMobile ? (
                                      <Badge variant="violet" className="!px-1.5 !py-0">
                                        手机App同步
                                      </Badge>
                                    ) : isAI ? (
                                      <Badge variant="emerald" className="!px-1.5 !py-0">
                                        AI 托管回复
                                      </Badge>
                                    ) : (
                                      <span>工作台{m.sender_name ? ` · ${m.sender_name}` : ''}</span>
                                    )}
                                    <span className="font-mono flex items-center gap-1">
                                      {timeShort}
                                      {renderAckIcon(m.ack_status)}
                                    </span>
                                  </>
                                )}
                              </div>
                            </div>
                          );
                        }
                      }

                      return (
                        <React.Fragment
                          key={
                            entry.clientKey ||
                            `${entry.kind}-${entry.kind === 'message' ? entry.msg.id : entry.fu.id}`
                          }
                        >
                          {showDateDivider && (
                            <div className="flex items-center justify-center my-4 select-none">
                              <span className="px-3 py-0.5 rounded-full bg-[#E2E8F0]/80 dark:bg-[#1A2436] border border-[#CBD5E1]/50 dark:border-[#28354C] text-xs font-medium text-[#64748B] dark:text-[#94A3B8]">
                                {formatDateDividerLabel(entry.iso)}
                              </span>
                            </div>
                          )}
                          {showChannelDivider && (
                            <div className="flex items-center justify-center my-2.5 select-none">
                              <span className="text-xs text-[#94A3B8] dark:text-[#64748B]">
                                通过「{channelLabel}」沟通
                              </span>
                            </div>
                          )}
                          <div className={spacingClass}>{bodyNode}</div>
                        </React.Fragment>
                      );
                    })}
                  </div>
                </div>

                {/* 底部条件渲染：无坐席归属会话显示池子状态与「接入 / 捞回」防撞单门禁，已认领显示「回复 / 内部备注」双模输入舱 */}
                <div className="px-4 pb-3 pt-2 bg-[#F6F8FB] dark:bg-[#0D121D] shrink-0">
                  {!activeContact.owner_user_id ? (
                    (() => {
                      const poolKey = activePoolInfo?.currentPool || 'pool_unassigned';
                      const gateMeta: Record<
                        PoolTargetKey,
                        {
                          badgeText: string;
                          badgeClass: string;
                          hintText: string;
                          claimLabel: string;
                        }
                      > = {
                        pool_key: {
                          badgeText: '重点客户池 · 待认领接入',
                          badgeClass:
                            'bg-rose-50 dark:bg-rose-950/50 border-rose-200 dark:border-rose-800/70 text-rose-700 dark:text-rose-300',
                          hintText: '该线索已标记为重点客户且当前无负责人；接入锁定归属后可立即跟进',
                          claimLabel: '接入重点客户（锁定归属并开始回复）',
                        },
                        pool_valid: {
                          badgeText: '有效跟进池 · 待认领接入',
                          badgeClass:
                            'bg-emerald-50 dark:bg-emerald-950/50 border-emerald-200 dark:border-emerald-800/70 text-emerald-700 dark:text-emerald-300',
                          hintText: '该线索已确认为有效采购意向且当前无负责人；接入锁定归属后可继续跟进',
                          claimLabel: '接入会话（锁定归属并开始回复）',
                        },
                        pool_invalid: {
                          badgeText: '无效线索池 · 只读归档中',
                          badgeClass:
                            'bg-slate-100 dark:bg-slate-800/80 border-slate-300 dark:border-slate-700 text-slate-700 dark:text-slate-300',
                          hintText: '该会话已被标记为无效线索并释放归属；如系误判可点击下方按钮捞回跟进',
                          claimLabel: '捞回会话（恢复跟进并锁定归属）',
                        },
                        pool_nurture: {
                          badgeText: '待培育池 · 只读沉淀中',
                          badgeClass:
                            'bg-amber-50 dark:bg-amber-950/50 border-amber-200 dark:border-amber-800/70 text-amber-700 dark:text-amber-300',
                          hintText: '该客户处于待培育池且未分配负责人；若客户主动发新消息将自动激活，也可手动认领',
                          claimLabel: '认领激活（锁定归属并恢复跟进）',
                        },
                        pool_unassigned: {
                          badgeText: '待分配公海 · 只读围观中',
                          badgeClass:
                            'bg-amber-50 dark:bg-amber-950/50 border-amber-200 dark:border-amber-800/70 text-amber-700 dark:text-amber-300',
                          hintText: '为防止多位坐席同时打字抢单撞车，请先点击下方按钮锁定会话归属',
                          claimLabel: '接入会话（锁定归属并开始回复）',
                        },
                      };
                      const gm = gateMeta[poolKey] || gateMeta.pool_unassigned;
                      return (
                        <div className="max-w-[780px] mx-auto w-full rounded-xl border border-[#CBD5E1] dark:border-[#2A3548] bg-white dark:bg-[#121826] p-4 shadow-sm space-y-3">
                          <div className="flex flex-wrap items-center justify-between gap-2 pb-2.5 border-b border-[#F1F5F9] dark:border-[#222B3C] text-xs">
                            <div className="flex items-center gap-2 flex-wrap">
                              <span
                                className={`px-2 py-0.5 rounded-full border font-semibold ${gm.badgeClass}`}
                              >
                                {gm.badgeText}
                              </span>
                              <span className="text-[#64748B] dark:text-[#94A3B8]">
                                {gm.hintText}
                              </span>
                            </div>
                            {user?.role === 'admin' && teamUsers.length > 0 && (
                              <div className="w-44">
                                <SelectField
                                  compact
                                  value=""
                                  onChange={(e) => {
                                    const val = Number(e.target.value);
                                    if (val > 0) handleTransfer(val);
                                  }}
                                >
                                  <option value="">指派给指定坐席...</option>
                                  {teamUsers.map((u) => (
                                    <option key={u.id} value={u.id}>
                                      指派：{u.display_name}
                                    </option>
                                  ))}
                                </SelectField>
                              </div>
                            )}
                          </div>

                          <div className="flex items-center justify-center py-1">
                            <button
                              type="button"
                              disabled={poolBusy}
                              onClick={() => handlePoolAction('claim')}
                              className="ui-btn-primary h-10 px-6 text-sm font-semibold shadow-sm shadow-blue-500/20"
                            >
                              <UserCheck className="w-4 h-4" />
                              <span>{poolBusy ? '正在锁定归属...' : gm.claimLabel}</span>
                            </button>
                          </div>
                        </div>
                      );
                    })()
                  ) : (
                    <form
                      onSubmit={handleComposerSubmit}
                      className={`max-w-[780px] mx-auto w-full rounded-xl border shadow-sm transition-all relative ${
                        composerMode === 'whisper'
                          ? 'border-amber-300 dark:border-amber-700/70 bg-amber-50/75 dark:bg-amber-950/25 focus-within:border-amber-500'
                          : composerMode === 'manual'
                          ? 'border-[#93C5FD] dark:border-[#1E40AF]/80 bg-[#EFF6FF]/60 dark:bg-[#1E3A8A]/20 focus-within:border-[#2563EB]'
                          : 'border-[#CBD5E1] dark:border-[#2A3548] bg-white dark:bg-[#121826] focus-within:border-[#2563EB] focus-within:ring-[3px] focus-within:ring-[#2563EB]/10'
                      }`}
                    >
                      <input
                        ref={fileInputRef}
                        type="file"
                        className="hidden"
                        onChange={(e) => {
                          const f = e.target.files?.[0];
                          if (f) stageNewFile(f);
                        }}
                      />

                      {/* 舱顶控制条：左「回复客户 / 跟进小记 / 内部批注」切换 + 右上下文信息 */}
                      <div
                        className={`min-h-[42px] px-3 py-1.5 border-b rounded-t-xl flex flex-wrap items-center justify-between gap-2 ${
                          composerMode === 'whisper'
                            ? 'bg-amber-100/70 dark:bg-amber-950/45 border-amber-200 dark:border-amber-800/70'
                            : composerMode === 'manual'
                            ? 'bg-[#DBEAFE]/70 dark:bg-[#1E3A8A]/35 border-[#BFDBFE] dark:border-[#1E40AF]/70'
                            : 'bg-[#F8FAFC] dark:bg-[#151E30] border-[#E2E8F0] dark:border-[#222B3C]'
                        }`}
                      >
                        <div className="inline-flex items-center p-0.5 rounded-lg bg-[#E2E8F0]/70 dark:bg-[#0D121D] border border-[#CBD5E1]/60 dark:border-[#263147]">
                          <button
                            type="button"
                            onClick={() => setComposerMode('reply')}
                            className={`h-7 px-2.5 rounded-md text-xs font-semibold inline-flex items-center gap-1.5 transition-all ${
                              composerMode === 'reply'
                                ? 'bg-white dark:bg-[#1E293B] text-[#0F172A] dark:text-white shadow-sm'
                                : 'text-[#64748B] dark:text-[#94A3B8] hover:text-[#0F172A] dark:hover:text-white'
                            }`}
                          >
                            <Send className="w-3 h-3" />
                            <span>回复客户</span>
                          </button>
                          <button
                            type="button"
                            onClick={() => setComposerMode('manual')}
                            className={`h-7 px-2.5 rounded-md text-xs font-semibold inline-flex items-center gap-1.5 transition-all ${
                              composerMode === 'manual'
                                ? 'bg-[#2563EB] text-white shadow-sm'
                                : 'text-[#64748B] dark:text-[#94A3B8] hover:text-[#0F172A] dark:hover:text-white'
                            }`}
                          >
                            <FileText className="w-3 h-3" />
                            <span>跟进小记</span>
                          </button>
                          <button
                            type="button"
                            onClick={() => setComposerMode('whisper')}
                            className={`h-7 px-2.5 rounded-md text-xs font-semibold inline-flex items-center gap-1.5 transition-all ${
                              composerMode === 'whisper'
                                ? 'bg-amber-500 text-white shadow-sm'
                                : 'text-[#64748B] dark:text-[#94A3B8] hover:text-[#0F172A] dark:hover:text-white'
                            }`}
                          >
                            <Lock className="w-3 h-3" />
                            <span>内部批注</span>
                          </button>
                        </div>

                        {composerMode === 'reply' ? (
                          <div className="flex flex-wrap items-center gap-2 min-w-0">
                            <div className="w-52">
                              <SelectField
                                compact
                                disabled={composerSwitching}
                                value={selectedChannelId}
                                onChange={(e) => setSelectedChannelId(Number(e.target.value))}
                              >
                                {sendableChannels.length === 0 && (
                                  <option value={0}>无可用通道</option>
                                )}
                                {sendableChannels.map((ch) => {
                                  const reachMeta = channelWindows.find(
                                    (w) => w.channel_id === ch.id
                                  );
                                  const isUnreachable = reachMeta?.can_reach === false;
                                  const prefix =
                                    ch.channel_type === 'waba_api'
                                      ? 'WA API · '
                                      : ch.share_mode === 'shared_main'
                                      ? 'WA 主号 · '
                                      : 'WA 私号 · ';
                                  const suffix = isUnreachable
                                    ? ' · 不可达'
                                    : isColdQrChannel(ch)
                                    ? ' · 未互动'
                                    : '';
                                  return (
                                    <option key={ch.id} value={ch.id}>
                                      {prefix}
                                      {ch.name}
                                      {suffix}
                                    </option>
                                  );
                                })}
                              </SelectField>
                            </div>

                            {blockedByReach ? (
                              <span className="inline-flex items-center gap-1.5 px-2 py-0.5 rounded-full border text-xs font-medium whitespace-nowrap bg-rose-50 border-rose-200 text-rose-700 dark:bg-rose-950/50 dark:border-rose-800/70 dark:text-rose-300">
                                <span className="w-1.5 h-1.5 rounded-full shrink-0 bg-rose-500" />
                                <span>当前通道不可达</span>
                              </span>
                            ) : (
                              selectedChannelObj &&
                              isColdQrChannel(selectedChannelObj) && (
                                <span
                                  title="该通道与当前客户尚无任何历史互动记录，首次主动私信容易触发平台防骚扰风控，发送前需二次确认"
                                  className="inline-flex items-center gap-1 px-2 py-0.5 rounded-full border text-xs font-medium whitespace-nowrap bg-amber-50 border-amber-200 text-amber-700 dark:bg-amber-950/50 dark:border-amber-800/70 dark:text-amber-300"
                                >
                                  <ShieldAlert className="w-3 h-3 shrink-0" />
                                  <span>首次陌生触达 · 防封高危</span>
                                </span>
                              )
                            )}

                            {!blockedByReach &&
                              selectedChannelObj?.channel_type === 'waba_api' && (
                                <span
                                  className={`inline-flex items-center gap-1.5 px-2 py-0.5 rounded-full border text-xs font-medium whitespace-nowrap ${
                                    selectedWindowStatus.tone === 'emerald'
                                      ? 'bg-emerald-50 border-emerald-200 text-emerald-700 dark:bg-emerald-950/50 dark:border-emerald-800/70 dark:text-emerald-300'
                                      : selectedWindowStatus.tone === 'amber'
                                      ? 'bg-amber-50 border-amber-200 text-amber-700 dark:bg-amber-950/50 dark:border-amber-800/70 dark:text-amber-300'
                                      : 'bg-[#F1F5F9] border-[#E2E8F0] text-[#64748B] dark:bg-[#1E293B] dark:border-[#334155] dark:text-[#94A3B8]'
                                  }`}
                                >
                                  <span
                                    className={`w-1.5 h-1.5 rounded-full shrink-0 ${
                                      selectedWindowStatus.tone === 'emerald'
                                        ? 'bg-emerald-500'
                                        : selectedWindowStatus.tone === 'amber'
                                        ? 'bg-amber-500'
                                        : 'bg-slate-400'
                                    }`}
                                  />
                                  <span>{selectedWindowStatus.label}</span>
                                </span>
                              )}

                            <div ref={langMenuRef} className="relative">
                              <button
                                type="button"
                                disabled={composerSwitching}
                                onClick={() => setLangMenuOpen((v) => !v)}
                                title="选择发送目标语言、自定义语种或原文直发"
                                className={`h-7 px-2.5 rounded-lg border text-xs font-medium inline-flex items-center gap-1.5 transition-colors ${
                                  isRawSend
                                    ? 'bg-amber-50 dark:bg-amber-950/35 border-amber-200 dark:border-amber-800/70 text-amber-800 dark:text-amber-200 hover:bg-amber-100/80 dark:hover:bg-amber-950/50'
                                    : 'bg-white dark:bg-[#0D121D] border-[#CBD5E1] dark:border-[#243047] text-[#0F172A] dark:text-[#E2E8F0] hover:border-[#2563EB]/60'
                                }`}
                              >
                                <Languages className="w-3.5 h-3.5 shrink-0 opacity-80" />
                                <span className="max-w-[110px] truncate">
                                  {isRawSend ? '原文发送' : `译为：${activeLangLabel}`}
                                </span>
                                {isCustomTargetLang && (
                                  <span className="px-1 py-0.2 rounded bg-blue-50 dark:bg-blue-950/60 text-[10px] text-[#2563EB] dark:text-[#60A5FA] font-semibold">
                                    自定义
                                  </span>
                                )}
                                <ChevronDown className="w-3 h-3 opacity-60 shrink-0" />
                              </button>

                              {langMenuOpen && (
                                <div className="absolute left-0 bottom-full mb-2 w-64 rounded-xl ui-float p-2 z-40 shadow-xl space-y-1.5">
                                  <div className="relative">
                                    <Search className="w-3.5 h-3.5 text-[#94A3B8] absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none" />
                                    <input
                                      ref={langSearchInputRef}
                                      type="text"
                                      maxLength={32}
                                      value={langSearchQuery}
                                      onChange={(e) => setLangSearchQuery(e.target.value)}
                                      onKeyDown={(e) => {
                                        if (e.key === 'Enter' && trimmedLangQuery) {
                                          e.preventDefault();
                                          if (filteredLangDict.length === 1) {
                                            selectOutboundLang(filteredLangDict[0].code);
                                          } else if (!hasExactDictLangMatch) {
                                            selectOutboundLang(trimmedLangQuery);
                                          }
                                        }
                                      }}
                                      placeholder="搜索或输入任意自定义语言..."
                                      className="w-full h-8 pl-8 pr-7 rounded-lg text-xs bg-[#F8FAFC] dark:bg-[#0D121D] border border-[#E2E8F0] dark:border-[#243047] text-[#0F172A] dark:text-white placeholder:text-[#94A3B8] focus:outline-none focus:border-[#2563EB]"
                                    />
                                    {langSearchQuery && (
                                      <button
                                        type="button"
                                        onClick={() => setLangSearchQuery('')}
                                        className="absolute right-2 top-1/2 -translate-y-1/2 text-[#94A3B8] hover:text-[#0F172A] dark:hover:text-white"
                                      >
                                        <X className="w-3 h-3" />
                                      </button>
                                    )}
                                  </div>

                                  <button
                                    type="button"
                                    onClick={() => selectOutboundLang(OUTBOUND_LANG_RAW)}
                                    className={`w-full px-2.5 py-1.5 rounded-lg text-left text-xs flex items-center justify-between gap-2 transition-colors ${
                                      isRawSend
                                        ? 'bg-amber-50 dark:bg-amber-950/40 text-amber-800 dark:text-amber-200 font-semibold'
                                        : 'hover:bg-[#F8FAFC] dark:hover:bg-[#192234] text-[#0F172A] dark:text-[#E2E8F0]'
                                    }`}
                                  >
                                    <span className="truncate">原文发送（不翻译直发）</span>
                                    {isRawSend && <Check className="w-3.5 h-3.5 shrink-0" />}
                                  </button>

                                  <div className="border-t border-[#F1F5F9] dark:border-[#1E293B]" />

                                  <div className="max-h-48 overflow-y-auto space-y-0.5 pr-0.5">
                                    {filteredLangDict.map((item) => {
                                      const selected =
                                        !isRawSend &&
                                        targetLang.trim().toLowerCase() === item.code.toLowerCase();
                                      return (
                                        <button
                                          key={item.code}
                                          type="button"
                                          onClick={() => selectOutboundLang(item.code)}
                                          className={`w-full px-2.5 py-1.5 rounded-lg text-left text-xs flex items-center justify-between gap-2 transition-colors ${
                                            selected
                                              ? 'bg-[#EFF6FF] dark:bg-[#1E3A8A]/35 text-[#2563EB] dark:text-[#60A5FA] font-semibold'
                                              : 'hover:bg-[#F8FAFC] dark:hover:bg-[#192234] text-[#0F172A] dark:text-[#E2E8F0]'
                                          }`}
                                        >
                                          <span className="truncate flex items-center gap-1.5">
                                            <span>译为：{item.label}</span>
                                            {item.label !== item.code && (
                                              <span className="text-[11px] font-mono text-[#94A3B8]">
                                                {item.code}
                                              </span>
                                            )}
                                          </span>
                                          <span className="flex items-center gap-1 shrink-0">
                                            {item.is_default && (
                                              <span className="text-[10px] px-1 py-0.2 rounded bg-slate-100 dark:bg-slate-800 text-[#64748B]">
                                                默认
                                              </span>
                                            )}
                                            {selected && <Check className="w-3.5 h-3.5" />}
                                          </span>
                                        </button>
                                      );
                                    })}

                                    {filteredLangDict.length === 0 && !trimmedLangQuery && (
                                      <div className="py-3 text-center text-[11px] text-[#94A3B8]">
                                        暂无常用语言字典项
                                      </div>
                                    )}
                                  </div>

                                  {trimmedLangQuery && !hasExactDictLangMatch && (
                                    <div className="pt-1 border-t border-[#F1F5F9] dark:border-[#1E293B] space-y-1">
                                      <button
                                        type="button"
                                        onClick={() => selectOutboundLang(trimmedLangQuery)}
                                        className="w-full px-2.5 py-1.5 rounded-lg bg-[#EFF6FF] hover:bg-[#DBEAFE] dark:bg-[#1E3A8A]/35 dark:hover:bg-[#1E3A8A]/55 text-[#1D4ED8] dark:text-[#93C5FD] text-xs font-semibold text-left flex items-center justify-between gap-2 transition-colors"
                                      >
                                        <span className="truncate">
                                          按自定义语言发送：「{trimmedLangQuery}」
                                        </span>
                                        <Sparkles className="w-3.5 h-3.5 shrink-0" />
                                      </button>
                                      {user?.role === 'admin' && (
                                        <button
                                          type="button"
                                          disabled={savingDictLang}
                                          onClick={() => handleAddCustomLangToDict(trimmedLangQuery)}
                                          className="w-full px-2.5 py-1 rounded-lg hover:bg-[#F8FAFC] dark:hover:bg-[#192234] text-[#475569] dark:text-[#CBD5E1] text-[11px] font-medium text-left flex items-center gap-1.5 transition-colors disabled:opacity-50"
                                        >
                                          <Plus className="w-3 h-3 shrink-0" />
                                          <span className="truncate">
                                            {savingDictLang
                                              ? '正在保存...'
                                              : '存入团队常用语言字典'}
                                          </span>
                                        </button>
                                      )}
                                    </div>
                                  )}

                                  {!trimmedLangQuery && (
                                    <div className="pt-1 border-t border-[#F1F5F9] dark:border-[#1E293B] space-y-0.5">
                                      <button
                                        type="button"
                                        onClick={() => langSearchInputRef.current?.focus()}
                                        className="w-full px-2.5 py-1.5 rounded-lg hover:bg-[#F8FAFC] dark:hover:bg-[#192234] text-xs font-medium text-[#2563EB] dark:text-[#60A5FA] text-left flex items-center gap-1.5 transition-colors"
                                      >
                                        <Plus className="w-3.5 h-3.5 shrink-0" />
                                        <span>自定义其他语言发送...</span>
                                      </button>
                                      {user?.role === 'admin' && (
                                        <button
                                          type="button"
                                          onClick={() => {
                                            setLangMenuOpen(false);
                                            openDictModal('languages');
                                          }}
                                          className="w-full px-2.5 py-1.5 rounded-lg hover:bg-[#F8FAFC] dark:hover:bg-[#192234] text-[11px] font-medium text-[#64748B] dark:text-[#94A3B8] text-left flex items-center gap-1.5 transition-colors"
                                        >
                                          <Settings2 className="w-3.5 h-3.5 shrink-0" />
                                          <span>配置常用翻译语言字典</span>
                                        </button>
                                      )}
                                    </div>
                                  )}
                                </div>
                              )}
                            </div>

                            {!isRawSend ? (
                              <SegmentedTabs<'preview' | 'direct'>
                                size="sm"
                                value={translateMode}
                                onChange={(m) => {
                                  if (composerSwitching) return;
                                  invalidatePreviewTranslation();
                                  setTranslateMode(m);
                                }}
                                options={[
                                  { value: 'preview', label: '发前预览' },
                                  { value: 'direct', label: '回车秒译' },
                                ]}
                              />
                            ) : (
                              <span className="h-7 px-2.5 rounded-lg bg-[#F1F5F9] dark:bg-[#192234] text-[11px] font-medium text-[#64748B] dark:text-[#94A3B8] inline-flex items-center">
                                不翻译 · 原文直发
                              </span>
                            )}
                          </div>
                        ) : composerMode === 'manual' ? (
                          <div className="flex flex-wrap items-center gap-1.5 text-xs">
                            <span className="text-[#1D4ED8] dark:text-[#93C5FD] font-medium">
                              记录电话/寄样/报价跟进流水（仅内部可见，不外发给买家）
                            </span>
                          </div>
                        ) : (
                          <div className="flex flex-wrap items-center gap-1.5 text-xs">
                            <span className="text-amber-800 dark:text-amber-300 font-medium">
                              仅内部团队可见（不外发给买家）
                            </span>
                            {whisperMentionChips.map((chip) => (
                              <button
                                key={chip.label}
                                type="button"
                                disabled={composerSwitching}
                                onClick={() => {
                                  if (composerSwitching) return;
                                  setWhisperDraft((prev) =>
                                    prev.startsWith(chip.insert) ? prev : `${chip.insert}${prev}`
                                  );
                                  composerTextareaRef.current?.focus();
                                }}
                                className="px-2 py-0.5 rounded-md bg-amber-200/70 hover:bg-amber-200 dark:bg-amber-900/60 dark:hover:bg-amber-900 text-amber-900 dark:text-amber-200 font-medium transition-colors"
                              >
                                {chip.label}
                              </button>
                            ))}
                          </div>
                        )}
                      </div>

                      {composerMode === 'reply' ? (
                        <>
                          {blockedByReach ? (
                            <div className="mx-3 mt-2.5 px-3 py-2 rounded-xl bg-rose-50 dark:bg-rose-950/40 border border-rose-200 dark:border-rose-800/70 flex flex-wrap items-center justify-between gap-2 text-xs">
                              <span className="text-rose-800 dark:text-rose-300 font-medium">
                                {unreachableReason}
                              </span>
                              {fallbackReachableChannel ? (
                                <button
                                  type="button"
                                  onClick={() => setSelectedChannelId(fallbackReachableChannel.id)}
                                  className="px-2.5 py-1 rounded-lg bg-[#2563EB] hover:bg-[#1D4ED8] text-white font-semibold transition-colors shrink-0"
                                >
                                  切换至「{fallbackReachableChannel.name}」回复
                                </button>
                              ) : user?.role === 'admin' ? (
                                <button
                                  type="button"
                                  onClick={() => setActiveTab('channels')}
                                  className="px-2.5 py-1 rounded-lg bg-[#2563EB] hover:bg-[#1D4ED8] text-white font-semibold transition-colors shrink-0"
                                >
                                  前往配置可用通道
                                </button>
                              ) : null}
                            </div>
                          ) : (
                            selectedWindowStatus.blockedByWindow && (
                              <div className="mx-3 mt-2.5 px-3 py-2 rounded-xl bg-amber-50 dark:bg-amber-950/40 border border-amber-200 dark:border-amber-800/70 flex flex-wrap items-center justify-between gap-2 text-xs">
                                <span className="text-amber-800 dark:text-amber-300 font-medium">
                                  官方 Cloud API 通道已超出 24 小时免费窗口（或客户尚未首响），Meta 禁止直接下发自由文本。
                                </span>
                                {fallbackUnlimitedChannel ? (
                                  <button
                                    type="button"
                                    onClick={() => setSelectedChannelId(fallbackUnlimitedChannel.id)}
                                    className="px-2.5 py-1 rounded-lg bg-[#2563EB] hover:bg-[#1D4ED8] text-white font-semibold transition-colors shrink-0"
                                  >
                                    切换至「{fallbackUnlimitedChannel.name}」跟进（扫码号无限制）
                                  </button>
                                ) : user?.role === 'admin' ? (
                                  <button
                                    type="button"
                                    onClick={() => setActiveTab('channels')}
                                    className="px-2.5 py-1 rounded-lg bg-[#2563EB] hover:bg-[#1D4ED8] text-white font-semibold transition-colors shrink-0"
                                  >
                                    前往接入扫码通道
                                  </button>
                                ) : null}
                              </div>
                            )
                          )}

                          {/* 引用消息条 */}
                          {quotedMsg && (
                            <div className="mx-3 mt-2.5 px-3 py-1.5 rounded-lg bg-[#F1F5F9] dark:bg-[#192234] border-l-2 border-[#2563EB] flex items-center justify-between gap-2 text-xs">
                              <span className="text-[#475569] dark:text-[#CBD5E1] truncate">
                                <span className="font-semibold">引用 {quotedMsg.sender}：</span>
                                {quotedMsg.text}
                              </span>
                              <button
                                type="button"
                                onClick={() => setQuotedMsg(null)}
                                className="text-[#94A3B8] hover:text-[#0F172A] dark:hover:text-white shrink-0"
                                title="取消引用"
                              >
                                <X className="w-3.5 h-3.5" />
                              </button>
                            </div>
                          )}

                          {/* 待发送附件预览条 */}
                          {stagedFile && (() => {
                            const stagedKind = classifyClientFile(stagedFile);
                            return (
                              <div className="mx-3 mt-2.5 p-2.5 rounded-xl bg-[#F8FAFC] dark:bg-[#151E30] border border-[#BFDBFE] dark:border-[#284373] flex items-center justify-between gap-3">
                                <div className="flex items-center gap-3 min-w-0 flex-1">
                                  {stagedKind === 'image' && stagedPreviewUrl ? (
                                    <img
                                      src={stagedPreviewUrl}
                                      alt="待发图片预览"
                                      className="w-11 h-11 rounded-lg object-cover border border-[#CBD5E1] dark:border-[#334155] shrink-0"
                                    />
                                  ) : stagedKind === 'video' &&
                                    stagedPreviewUrl &&
                                    !stagedVideoPreviewFailed ? (
                                    <video
                                      src={stagedPreviewUrl}
                                      muted
                                      preload="metadata"
                                      onError={() => setStagedVideoPreviewFailed(true)}
                                      className="w-16 h-11 rounded-lg object-cover bg-slate-950 border border-[#CBD5E1] dark:border-[#334155] shrink-0"
                                    />
                                  ) : stagedKind === 'video' ? (
                                    <div className="w-10 h-10 rounded-lg bg-[#EFF6FF] dark:bg-[#1E3A8A]/40 text-[#2563EB] dark:text-[#60A5FA] flex items-center justify-center shrink-0">
                                      <Film className="w-5 h-5" />
                                    </div>
                                  ) : stagedKind === 'audio' ? (
                                    <div className="w-10 h-10 rounded-lg bg-[#EFF6FF] dark:bg-[#1E3A8A]/40 text-[#2563EB] dark:text-[#60A5FA] flex items-center justify-center shrink-0">
                                      <Music className="w-5 h-5" />
                                    </div>
                                  ) : (
                                    <div className="w-10 h-10 rounded-lg bg-[#EFF6FF] dark:bg-[#1E3A8A]/40 text-[#2563EB] dark:text-[#60A5FA] flex items-center justify-center shrink-0">
                                      <FileText className="w-5 h-5" />
                                    </div>
                                  )}
                                  <div className="min-w-0 flex-1 space-y-1">
                                    <div className="text-[13px] font-semibold text-[#0F172A] dark:text-white truncate">
                                      {stagedFile.name}
                                    </div>
                                    <div className="text-xs font-mono text-[#64748B] dark:text-[#94A3B8]">
                                      {formatFileSize(stagedFile.size)} · 可在下方补充附言（留空可直接发送）
                                    </div>
                                    {stagedKind === 'audio' && stagedPreviewUrl && (
                                      <audio
                                        src={stagedPreviewUrl}
                                        controls
                                        preload="metadata"
                                        className="w-full max-w-[280px] h-8 block"
                                      />
                                    )}
                                  </div>
                                </div>
                                <button
                                  type="button"
                                  onClick={clearStagedFile}
                                  className="p-1.5 rounded-lg text-[#94A3B8] hover:text-rose-600 hover:bg-rose-50 dark:hover:bg-rose-950/40 transition-colors shrink-0"
                                  title="移除附件"
                                >
                                  <X className="w-4 h-4" />
                                </button>
                              </div>
                            );
                          })()}

                          {/* AI 译文核对浮层 */}
                          {!isRawSend && previewTranslated && (
                            <div className="mx-3 mt-2.5 p-2.5 rounded-xl bg-[#EFF6FF]/75 dark:bg-[#1E3A8A]/25 border border-[#BFDBFE] dark:border-[#1E40AF] space-y-1.5">
                              <div className="flex items-center justify-between text-xs text-[#1D4ED8] dark:text-[#93C5FD] font-medium">
                                <span className="flex items-center gap-1.5">
                                  <Sparkles className="w-3.5 h-3.5" />
                                  <span>
                                    AI 译文核对（{activeLangLabel}）— 核对无误后按回车或点击发送
                                  </span>
                                </span>
                                <button
                                  type="button"
                                  disabled={composerBlocked}
                                  onClick={invalidatePreviewTranslation}
                                  className="text-[#64748B] hover:text-[#0F172A] dark:hover:text-white disabled:opacity-50"
                                >
                                  取消预览
                                </button>
                              </div>
                              <textarea
                                rows={2}
                                disabled={composerBlocked}
                                value={previewTranslated}
                                onKeyDown={handleTextareaKeyDown}
                                onChange={(e) => setPreviewTranslated(e.target.value)}
                                className="w-full p-2 text-[13.5px] rounded-lg border border-[#BFDBFE] dark:border-[#2563EB]/50 bg-white dark:bg-[#0D121D] focus:outline-none focus:border-[#2563EB]"
                              />
                            </div>
                          )}

                          {/* 回复多行编辑区 */}
                          <textarea
                            ref={composerTextareaRef}
                            rows={3}
                            disabled={composerBlocked}
                            value={draft}
                            onKeyDown={handleTextareaKeyDown}
                            onPaste={handleTextareaPaste}
                            onChange={(e) => {
                              setDraft(e.target.value);
                              invalidatePreviewTranslation();
                            }}
                            placeholder={
                              sendableChannels.length === 0
                                ? '请先在左侧「消息通道」配置可用发信账号...'
                                : blockedByReach
                                ? `当前通道无法触达该客户：${unreachableReason}`
                                : selectedWindowStatus.blockedByWindow
                                ? '当前官方 API 号已超出 24 小时窗口，请点击上方按钮切换至扫码通道/私号，或切至「内部批注」...'
                                : stagedFile
                                ? '可选：输入附件附言（留空可直接发出附件，输入中文支持自动互译）...'
                                : isRawSend
                                ? '输入回复内容（当前为原文直发模式，Enter 直接发送原话 / Shift+Enter 换行 / Ctrl+V 粘贴截图或文件）...'
                                : '输入中文回复（Enter 译发 / Shift+Enter 换行 / Ctrl+V 粘贴文件 / 拖拽任意附件），自动完成互译与白名单风控校验...'
                            }
                            className="w-full px-3.5 pt-2.5 pb-1 text-[14px] bg-transparent text-[#0F172A] dark:text-[#F1F5F9] placeholder:text-[#94A3B8] focus:outline-none resize-none leading-relaxed disabled:opacity-60 disabled:cursor-not-allowed"
                          />

                          {/* 回复动作栏 */}
                          <div className="px-3 pb-2.5 pt-1 flex items-center justify-between gap-2 flex-wrap">
                            <div className="flex items-center gap-1.5">
                              <button
                                type="button"
                                disabled={composerBlocked}
                                onClick={() => fileInputRef.current?.click()}
                                className="h-8 px-2.5 rounded-lg hover:bg-[#F1F5F9] dark:hover:bg-[#1E293B] text-xs font-medium text-[#475569] dark:text-[#CBD5E1] inline-flex items-center gap-1.5 transition-colors disabled:opacity-50 disabled:pointer-events-none"
                                title="上传图片、音视频或任意格式文件（最大 100MB）"
                              >
                                <Paperclip className="w-3.5 h-3.5" />
                                <span>添加附件</span>
                              </button>

                              <div ref={composerEmojiRef} className="relative">
                                <button
                                  type="button"
                                  disabled={composerBlocked}
                                  onClick={() => setComposerEmojiOpen((v) => !v)}
                                  title="插入 Emoji 表情"
                                  className={`h-8 px-2.5 rounded-lg text-xs font-medium inline-flex items-center gap-1.5 transition-colors disabled:opacity-50 disabled:pointer-events-none ${
                                    composerEmojiOpen
                                      ? 'bg-[#EFF6FF] text-[#2563EB] dark:bg-[#1E3A8A]/45 dark:text-[#93C5FD]'
                                      : 'hover:bg-[#F1F5F9] dark:hover:bg-[#1E293B] text-[#475569] dark:text-[#CBD5E1]'
                                  }`}
                                >
                                  <Smile className="w-3.5 h-3.5" />
                                  <span>表情</span>
                                </button>

                                {composerEmojiOpen && (
                                  <EmojiPickerPopover
                                    title="插入 Emoji 表情"
                                    onSelect={(emoji) => insertEmojiIntoComposer(emoji)}
                                    className="absolute left-0 bottom-full mb-2"
                                  />
                                )}
                              </div>

                              <div ref={quickSnippetRef} className="relative">
                                <button
                                  type="button"
                                  disabled={composerBlocked}
                                  onClick={() => setQuickSnippetOpen((v) => !v)}
                                  className="h-8 px-2.5 rounded-lg hover:bg-[#F1F5F9] dark:hover:bg-[#1E293B] text-xs font-medium text-[#475569] dark:text-[#CBD5E1] inline-flex items-center gap-1.5 transition-colors disabled:opacity-50 disabled:pointer-events-none"
                                >
                                  <MessageSquareText className="w-3.5 h-3.5" />
                                  <span>快捷话术</span>
                                </button>

                                {quickSnippetOpen && (
                                  <div className="absolute left-0 bottom-full mb-2 w-72 rounded-xl ui-float p-2 z-40 space-y-1">
                                    <div className="px-2 py-1 text-xs font-semibold text-[#94A3B8]">
                                      一键填入外贸常用话术
                                    </div>
                                    {QUICK_SNIPPETS.map((sp) => (
                                      <button
                                        key={sp.label}
                                        type="button"
                                        disabled={composerBlocked}
                                        onClick={() => {
                                          if (composerBlocked) return;
                                          setDraft(sp.text);
                                          invalidatePreviewTranslation();
                                          setQuickSnippetOpen(false);
                                        }}
                                        className="w-full text-left px-2.5 py-1.5 rounded-lg hover:bg-[#F8FAFC] dark:hover:bg-[#192234] transition-colors"
                                      >
                                        <div className="text-xs font-semibold text-[#0F172A] dark:text-white">
                                          {sp.label}
                                        </div>
                                        <div className="text-xs text-[#64748B] dark:text-[#94A3B8] truncate">
                                          {sp.text}
                                        </div>
                                      </button>
                                    ))}
                                  </div>
                                )}
                              </div>

                              {!hasPrivateChannel && (
                                <button
                                  type="button"
                                  disabled={composerBlocked}
                                  onClick={handleFillPrivateIntroSnippet}
                                  className="h-8 px-2.5 rounded-lg hover:bg-[#EFF6FF] dark:hover:bg-[#1E3A8A]/35 text-xs font-medium text-[#2563EB] dark:text-[#60A5FA] transition-colors disabled:opacity-50 disabled:pointer-events-none"
                                >
                                  私号引流
                                </button>
                              )}

                              <button
                                type="button"
                                disabled={composerBlocked}
                                onClick={() => {
                                  if (!syncedActiveContact) return;
                                  const draftPoint = draft.trim();
                                  if (draftPoint) {
                                    triggerCopilotPrompt(
                                      `请针对当前客户「${syncedActiveContact.display_name}」，结合企业知识库把我的回复要点润色成得体专业的外贸回复，并调用 prepare_or_send_reply 生成待确认草稿（参考客户最新消息语种）：\n${draftPoint}`
                                    );
                                  } else {
                                    triggerCopilotPrompt(
                                      `请读取当前客户「${syncedActiveContact.display_name}」的最新消息并检索企业知识库，直接调用 prepare_or_send_reply 为我拟定一版可发送的双语回复草稿。`
                                    );
                                  }
                                }}
                                title={
                                  draft.trim()
                                    ? '结合知识库把当前输入的要点润色为双语回复草稿'
                                    : '自动读取客户最新消息并检索知识库生成回复草稿'
                                }
                                className="h-8 px-2.5 rounded-lg bg-[#EFF6FF]/90 hover:bg-[#DBEAFE] dark:bg-[#1E3A8A]/35 dark:hover:bg-[#1E3A8A]/55 text-xs font-semibold text-[#2563EB] dark:text-[#93C5FD] inline-flex items-center gap-1.5 transition-colors disabled:opacity-50 disabled:pointer-events-none"
                              >
                                <Sparkles className="w-3.5 h-3.5" />
                                <span>{draft.trim() ? 'AI 润色拟稿' : 'AI 帮回'}</span>
                              </button>
                            </div>

                            <div className="flex items-center gap-2">
                              {!isRawSend &&
                                translateMode === 'preview' &&
                                previewTranslated &&
                                draft.trim() && (
                                  <button
                                    type="button"
                                    disabled={translating || composerBlocked}
                                    onClick={handlePreviewTranslate}
                                    className="ui-btn-secondary h-8 px-3 text-xs"
                                  >
                                    重新翻译
                                  </button>
                                )}

                              <button
                                type="submit"
                                disabled={
                                  (translating &&
                                    !isRawSend &&
                                    translateMode === 'preview' &&
                                    !previewTranslated.trim()) ||
                                  composerBlocked ||
                                  (!draft.trim() && !stagedFile) ||
                                  !selectedChannelId
                                }
                                className="ui-btn-primary h-8 px-4 text-xs"
                              >
                                <Send className="w-3.5 h-3.5" />
                                <span>
                                  {translating &&
                                  !isRawSend &&
                                  translateMode === 'preview' &&
                                  !previewTranslated.trim()
                                    ? 'AI 翻译中...'
                                    : stagedFile && !draft.trim()
                                    ? '发送附件'
                                    : isRawSend
                                    ? '原文发送'
                                    : !hasTranslatableLetters(draft.trim())
                                    ? '立即发送'
                                    : translateMode === 'preview' && !previewTranslated
                                    ? '预览译文'
                                    : '立即发送'}
                                </span>
                              </button>
                            </div>
                          </div>
                        </>
                      ) : (
                        <>
                          {/* 跟进小记 / 内部批注输入区 */}
                          <textarea
                            ref={composerTextareaRef}
                            rows={3}
                            disabled={composerSwitching}
                            value={whisperDraft}
                            onKeyDown={handleTextareaKeyDown}
                            onChange={(e) => setWhisperDraft(e.target.value)}
                            placeholder={
                              composerMode === 'manual'
                                ? '记录电话沟通结论、寄样单号或回访计划（Enter 写入时间轴，不会外发给客户）...'
                                : '输入团队内部批注或报价审批说明（Enter 直接写入聊天时间轴，不会外发给客户）...'
                            }
                            className={`w-full px-3.5 pt-2.5 pb-1 text-[14px] bg-transparent text-[#0F172A] dark:text-[#F1F5F9] focus:outline-none resize-none leading-relaxed disabled:opacity-60 disabled:cursor-not-allowed ${
                              composerMode === 'manual'
                                ? 'placeholder:text-[#1D4ED8]/55 dark:placeholder:text-[#93C5FD]/50'
                                : 'placeholder:text-amber-700/60 dark:placeholder:text-amber-300/50'
                            }`}
                          />
                          <div className="px-3 pb-2.5 pt-1 flex items-center justify-between gap-2">
                            <div className="flex items-center gap-2">
                              <div ref={composerEmojiRef} className="relative">
                                <button
                                  type="button"
                                  disabled={composerSwitching}
                                  onClick={() => setComposerEmojiOpen((v) => !v)}
                                  title="插入 Emoji 表情"
                                  className={`h-7 px-2 rounded-lg text-xs font-medium inline-flex items-center gap-1 transition-colors ${
                                    composerEmojiOpen
                                      ? 'bg-white/90 dark:bg-[#1E293B] text-[#2563EB] dark:text-[#93C5FD] shadow-sm'
                                      : composerMode === 'manual'
                                      ? 'text-[#1D4ED8] dark:text-[#93C5FD] hover:bg-blue-100/70 dark:hover:bg-blue-900/40'
                                      : 'text-amber-800 dark:text-amber-300 hover:bg-amber-200/60 dark:hover:bg-amber-900/40'
                                  }`}
                                >
                                  <Smile className="w-3.5 h-3.5" />
                                  <span>表情</span>
                                </button>

                                {composerEmojiOpen && (
                                  <EmojiPickerPopover
                                    title="插入 Emoji 表情"
                                    onSelect={(emoji) => insertEmojiIntoComposer(emoji)}
                                    className="absolute left-0 bottom-full mb-2"
                                  />
                                )}
                              </div>

                              <span
                                className={`text-xs ${
                                  composerMode === 'manual'
                                    ? 'text-[#1D4ED8]/80 dark:text-[#93C5FD]/80'
                                    : 'text-amber-800/80 dark:text-amber-300/80'
                                }`}
                              >
                                Enter 写入时间轴 · Shift+Enter 换行
                              </span>
                            </div>
                            <button
                              type="submit"
                              disabled={composerSwitching || !whisperDraft.trim()}
                              className={`h-8 px-4 rounded-lg disabled:opacity-50 text-white text-xs font-semibold inline-flex items-center gap-1.5 transition-colors ${
                                composerMode === 'manual'
                                  ? 'bg-[#2563EB] hover:bg-[#1D4ED8]'
                                  : 'bg-amber-600 hover:bg-amber-700'
                              }`}
                            >
                              {composerMode === 'manual' ? (
                                <FileText className="w-3.5 h-3.5" />
                              ) : (
                                <Lock className="w-3.5 h-3.5" />
                              )}
                              <span>
                                {composerMode === 'manual' ? '添加跟进小记' : '添加内部批注'}
                              </span>
                            </button>
                          </div>
                        </>
                      )}
                    </form>
                  )}
                </div>
              </div>

              {/* 右四栏：双 Tab 客户档案与跟进动态栏 */}
              {profileDrawerOpen && (
                <aside className="w-[308px] border-l border-[#E2E8F0] dark:border-[#222B3C] bg-white dark:bg-[#121826] flex flex-col min-h-0 shrink-0">
                  {/* 顶部双 Tab 切换 */}
                  <div className="shrink-0 px-3.5 pt-3 pb-2.5 border-b border-[#E2E8F0] dark:border-[#222B3C]">
                    <div className="grid grid-cols-2 gap-1 p-1 rounded-lg bg-[#EEF2F6] dark:bg-[#0D121D] border border-[#E2E8F0]/80 dark:border-[#222B3C]">
                      <button
                        type="button"
                        onClick={() => setRightDrawerTab('profile')}
                        className={`h-7 rounded-md text-xs inline-flex items-center justify-center gap-1.5 transition-all px-2 ${
                          rightDrawerTab === 'profile'
                            ? 'bg-white dark:bg-[#1E293B] text-[#0F172A] dark:text-white shadow-sm font-semibold'
                            : 'text-[#64748B] dark:text-[#94A3B8] hover:text-[#0F172A] dark:hover:text-white font-medium'
                        }`}
                      >
                        {activeContact.is_group ? (
                          <Users className="w-3.5 h-3.5 shrink-0" />
                        ) : (
                          <UserCheck className="w-3.5 h-3.5 shrink-0" />
                        )}
                        <span>{activeContact.is_group ? '群组信息' : '客户档案'}</span>
                      </button>
                      <button
                        type="button"
                        onClick={() => setRightDrawerTab('followups')}
                        className={`h-7 rounded-md text-xs inline-flex items-center justify-center gap-1.5 transition-all px-2 ${
                          rightDrawerTab === 'followups'
                            ? 'bg-white dark:bg-[#1E293B] text-[#0F172A] dark:text-white shadow-sm font-semibold'
                            : 'text-[#64748B] dark:text-[#94A3B8] hover:text-[#0F172A] dark:hover:text-white font-medium'
                        }`}
                      >
                        <History className="w-3.5 h-3.5 shrink-0" />
                        <span>跟进动态</span>
                        {followUpCounts.all > 0 && (
                          <span
                            className={`px-1.5 py-0 rounded-full text-[11px] font-mono leading-4 ${
                              rightDrawerTab === 'followups'
                                ? 'bg-[#EFF6FF] dark:bg-[#1E3A8A]/60 text-[#2563EB] dark:text-[#60A5FA]'
                                : 'bg-white/85 dark:bg-[#1E293B] text-[#64748B] dark:text-[#94A3B8]'
                            }`}
                          >
                            {followUpCounts.all}
                          </span>
                        )}
                        {rightDrawerTab !== 'followups' &&
                          Boolean(
                            activeContact.last_whisper_id &&
                              activeContact.last_whisper_author_id !== user?.id &&
                              (whisperReadMap[activeContact.id] || 0) < activeContact.last_whisper_id
                          ) && <span className="w-1.5 h-1.5 rounded-full bg-amber-500 shrink-0" />}
                      </button>
                    </div>
                  </div>

                  {rightDrawerTab === 'profile' ? (
                    <div className="flex-1 min-h-0 overflow-y-auto p-3.5 pb-6 space-y-3">
                  {/* 顶部 CRM 档案状态条 / 群组说明卡 / 一键建档引导卡 */}
                  {activeContact.is_group ? (
                    <div className="rounded-xl border border-violet-200 dark:border-violet-800/60 bg-violet-50/75 dark:bg-violet-950/30 p-3 space-y-1.5 text-xs">
                      <div className="flex items-center justify-between gap-2">
                        <span className="font-semibold text-violet-800 dark:text-violet-300 inline-flex items-center gap-1.5">
                          <Users className="w-3.5 h-3.5" />
                          <span>WhatsApp 群聊协同会话</span>
                        </span>
                        <Badge variant="violet">群组</Badge>
                      </div>
                      <p className="text-[#475569] dark:text-[#94A3B8] leading-relaxed">
                        群会话独立于单客 CRM 漏斗统计；支持群成员号码脱敏、工作台事前拦截、手机端 1 秒事后审计与防撤回固证。
                      </p>
                    </div>
                  ) : activeContact.is_crm_archived ? (
                    <div className="rounded-xl border border-emerald-200 dark:border-emerald-800/60 bg-emerald-50/75 dark:bg-emerald-950/30 px-3 py-2 flex items-center justify-between gap-2 text-xs">
                      <span className="font-semibold text-emerald-700 dark:text-emerald-300 truncate">
                        已正式建档 · CRM 客户资产
                      </span>
                      {user?.role === 'admin' && (
                        <button
                          type="button"
                          onClick={() => setActiveTab('crm')}
                          className="text-xs font-semibold text-[#2563EB] dark:text-[#60A5FA] hover:underline shrink-0"
                        >
                          前往 CRM
                        </button>
                      )}
                    </div>
                  ) : (
                    <div className="rounded-xl border border-dashed border-[#93C5FD] dark:border-[#1E40AF] bg-[#EFF6FF]/60 dark:bg-[#1E3A8A]/20 p-3 space-y-2">
                      <div className="flex items-center justify-between gap-2">
                        <span className="text-xs font-semibold text-[#1E3A8A] dark:text-[#93C5FD]">
                          临时会话访客（未入 CRM）
                        </span>
                        <Badge variant="neutral">待筛选</Badge>
                      </div>
                      <p className="text-xs text-[#64748B] dark:text-[#94A3B8] leading-relaxed">
                        进线会话不会自动建立客户档案。确认属于真实采购意向后，可一键建档入库并开启漏斗阶段跟进。
                      </p>
                      <button
                        type="button"
                        onClick={openEnrollModal}
                        className="w-full h-8 rounded-lg bg-[#2563EB] hover:bg-[#1D4ED8] text-white text-xs font-semibold inline-flex items-center justify-center gap-1.5 transition-colors shadow-xs"
                      >
                        <UserPlus className="w-3.5 h-3.5" />
                        <span>+ 正式建档入库</span>
                      </button>
                    </div>
                  )}

                  {/* 分段 1：联系人信息（归属流转 + 双轨通道 + JID 图谱） */}
                  <div className="space-y-2.5 pb-3 border-b border-[#E2E8F0] dark:border-[#222B3C]">
                    <button
                      type="button"
                      onClick={() => toggleSection('contact')}
                      className="w-full flex items-center justify-between text-left"
                    >
                      <span className="flex items-center gap-2 text-xs font-semibold text-[#0F172A] dark:text-white">
                        <span className="w-1 h-3.5 rounded-full bg-[#2563EB]" />
                        <span>{activeContact.is_group ? '群归属与通道' : '联系人信息'}</span>
                      </span>
                      {accOpen.contact ? (
                        <ChevronDown className="w-3.5 h-3.5 text-[#94A3B8]" />
                      ) : (
                        <ChevronRight className="w-3.5 h-3.5 text-[#94A3B8]" />
                      )}
                    </button>

                    {accOpen.contact && (
                      <div className="space-y-2.5">
                        <div className="rounded-xl bg-[#F8FAFC] dark:bg-[#151E30] p-3 space-y-2.5">
                          <div
                            ref={poolMenuRef}
                            className={poolMenuOpen ? 'relative z-30' : 'relative'}
                          >
                            <div className="flex items-center justify-between gap-2">
                              <div className="flex items-center gap-2 min-w-0 flex-1">
                                <Avatar
                                  name={activeContact.display_name}
                                  src={buildMediaURL(activeContact.avatar_url)}
                                  size="sm"
                                />
                                <div className="min-w-0">
                                  <div className="text-xs font-semibold text-[#0F172A] dark:text-white truncate">
                                    {activeContact.display_name}
                                  </div>
                                  <div className="text-xs text-[#64748B] dark:text-[#94A3B8] truncate">
                                    {activeContact.owner_user_id
                                      ? `${activeContact.is_group ? '主负责人' : '接待人'}：${activeOwnerName}${
                                          activePoolInfo?.currentPool === 'pool_key'
                                            ? ' · 重点客户池'
                                            : activePoolInfo?.currentPool === 'pool_valid'
                                            ? ' · 有效跟进池'
                                            : activePoolInfo?.currentPool === 'pool_nurture'
                                            ? ' · 待培育池'
                                            : activePoolInfo?.currentPool === 'pool_invalid'
                                            ? ' · 无效线索池'
                                            : ''
                                        }`
                                      : activePoolInfo?.currentPool === 'pool_invalid'
                                      ? '状态：无效线索池（无归属）'
                                      : activePoolInfo?.currentPool === 'pool_nurture'
                                      ? '状态：待培育池（无归属）'
                                      : activePoolInfo?.currentPool === 'pool_key'
                                      ? '状态：重点客户池（待认领）'
                                      : activePoolInfo?.currentPool === 'pool_valid'
                                      ? '状态：有效跟进池（待认领）'
                                      : '状态：待分配公海'}
                                  </div>
                                </div>
                              </div>

                              <div className="flex items-center gap-1 shrink-0">
                                {activeContact.is_group &&
                                  activeContact.owner_user_id &&
                                  user?.role !== 'admin' &&
                                  activeContact.owner_user_id !== user?.id && (
                                    <Badge
                                      variant={
                                        user?.id && groupPrivJoinedIds.includes(user.id)
                                          ? 'emerald'
                                          : 'violet'
                                      }
                                    >
                                      {user?.id && groupPrivJoinedIds.includes(user.id)
                                        ? '私号在群'
                                        : '协作成员'}
                                    </Badge>
                                  )}
                                {!activeContact.owner_user_id && (
                                  <button
                                    type="button"
                                    disabled={poolBusy}
                                    onClick={() => handlePoolAction('claim')}
                                    className="px-2 py-1 rounded-lg bg-[#2563EB] hover:bg-[#1D4ED8] text-white text-xs font-semibold inline-flex items-center gap-1 transition-colors shrink-0"
                                  >
                                    <UserCheck className="w-3 h-3" />
                                    <span>
                                      {activePoolInfo?.currentPool === 'pool_invalid'
                                        ? '捞回'
                                        : activePoolInfo?.currentPool === 'pool_nurture'
                                        ? '认领'
                                        : '接入'}
                                    </span>
                                  </button>
                                )}
                                {canManageActivePool && (
                                  <button
                                    type="button"
                                    disabled={poolBusy}
                                    onClick={() => {
                                      setCollabMenuOpen(false);
                                      setPoolMenuOpen((v) => !v);
                                    }}
                                    className={`px-2.5 py-1 rounded-lg border text-xs font-semibold inline-flex items-center gap-1 transition-all shrink-0 ${
                                      poolMenuOpen
                                        ? 'border-[#2563EB] bg-[#2563EB] text-white shadow-sm shadow-blue-500/25 ring-2 ring-[#2563EB]/20'
                                        : 'border-[#CBD5E1] dark:border-[#334155] bg-white dark:bg-[#121826] text-[#1E293B] dark:text-[#E2E8F0] shadow-[0_1px_2px_rgba(15,23,42,0.04)] hover:border-[#2563EB] hover:text-[#2563EB] dark:hover:border-[#60A5FA] dark:hover:text-[#60A5FA]'
                                    }`}
                                    title="将该会话/客户移入指定流转池"
                                  >
                                    <ArrowRightLeft className="w-3 h-3" />
                                    <span>移入池子</span>
                                    <ChevronDown
                                      className={`w-3 h-3 opacity-80 transition-transform ${
                                        poolMenuOpen ? 'rotate-180' : ''
                                      }`}
                                    />
                                  </button>
                                )}
                              </div>
                            </div>

                            {poolMenuOpen && canManageActivePool && (
                              <div className="absolute -left-3 -right-3 top-full mt-2.5 z-40 rounded-xl border border-[#94A3B8]/75 dark:border-[#3B4963] bg-white dark:bg-[#161F33] shadow-[0_20px_48px_-8px_rgba(15,23,42,0.28),0_8px_20px_-4px_rgba(15,23,42,0.14)] ring-1 ring-slate-900/5 dark:ring-white/10 animate-modal">
                                <span
                                  aria-hidden="true"
                                  className="pointer-events-none absolute -top-[6px] right-8 z-10 h-3 w-3 rotate-45 border-l border-t border-[#94A3B8]/75 dark:border-[#3B4963] bg-[#EEF2F6] dark:bg-[#1E293B]"
                                />
                                <div className="rounded-[11px] overflow-hidden">
                                  <div className="px-3 py-2 bg-[#EEF2F6] dark:bg-[#1E293B] border-b border-[#CBD5E1]/70 dark:border-[#2A364F] flex items-center justify-between gap-2">
                                    <span className="text-xs font-bold text-[#0F172A] dark:text-white inline-flex items-center gap-1.5">
                                      <ArrowRightLeft className="w-3.5 h-3.5 text-[#2563EB] dark:text-[#60A5FA]" />
                                      <span>移入流转池</span>
                                    </span>
                                    <span className="text-[11px] font-medium px-1.5 py-0.5 rounded bg-white/90 dark:bg-[#0F172A]/70 text-[#475569] dark:text-[#CBD5E1] border border-[#CBD5E1]/70 dark:border-[#334155] truncate">
                                      {activeContact.is_group
                                        ? activeContact.owner_user_id
                                          ? '当前：跟进群聊'
                                          : '当前：待分配公海'
                                        : (() => {
                                            const matched = POOL_MOVE_OPTIONS.find(
                                              (o) => o.key === activePoolInfo?.currentPool
                                            );
                                            return matched ? `当前：${matched.label}` : '当前：未定级';
                                          })()}
                                    </span>
                                  </div>

                                  <div className="p-2 bg-[#F8FAFC] dark:bg-[#111827] space-y-1.5">
                                    {(activeContact.is_group
                                      ? POOL_MOVE_OPTIONS.filter((o) => o.key === 'pool_unassigned')
                                      : POOL_MOVE_OPTIONS
                                    ).map((opt) => {
                                      const isCurrent = activePoolInfo?.currentPool === opt.key;
                                      const hasOwner = Boolean(activeContact.owner_user_id);
                                      const willRelease = opt.defaultRelease ? true : poolReleaseOwner;
                                      const ownerTag = hasOwner
                                        ? willRelease
                                          ? '释放归属'
                                          : '保留归属'
                                        : '无归属';
                                      return (
                                        <button
                                          key={opt.key}
                                          type="button"
                                          disabled={poolBusy}
                                          onClick={() => handleMoveToPool(opt.key)}
                                          className={`group w-full px-2.5 py-2 rounded-xl border text-left transition-all duration-150 flex items-start justify-between gap-2 disabled:opacity-50 ${
                                            isCurrent
                                              ? opt.activeCardClass
                                              : `border-[#CBD5E1]/90 dark:border-[#2B3852] bg-white dark:bg-[#182235] shadow-[0_1px_2px_rgba(15,23,42,0.04)] hover:shadow-sm ${opt.hoverCardClass}`
                                          }`}
                                        >
                                          <div className="flex items-start gap-2.5 min-w-0">
                                            <span
                                              className={`w-7 h-7 rounded-lg shrink-0 mt-0.5 flex items-center justify-center transition-transform duration-150 group-hover:scale-105 ${opt.iconBoxClass}`}
                                            >
                                              <opt.Icon className="w-4 h-4" />
                                            </span>
                                            <div className="min-w-0">
                                              <div className="text-xs font-bold text-[#0F172A] dark:text-white flex items-center gap-1.5">
                                                <span className="truncate">{opt.label}</span>
                                                {isCurrent && (
                                                  <span
                                                    className={`text-[10px] px-1.5 py-0 rounded font-semibold shrink-0 inline-flex items-center gap-0.5 ${opt.activeBadgeClass}`}
                                                  >
                                                    <Check className="w-2.5 h-2.5" />
                                                    <span>当前</span>
                                                  </span>
                                                )}
                                              </div>
                                              <div className="mt-0.5 text-[11px] text-[#475569] dark:text-[#94A3B8] leading-snug">
                                                {opt.desc}
                                              </div>
                                            </div>
                                          </div>
                                          <span
                                            className={`shrink-0 mt-0.5 px-1.5 py-0.5 rounded text-[10px] font-medium ${
                                              hasOwner && willRelease
                                                ? 'bg-amber-50 text-amber-700 border border-amber-200/90 dark:bg-amber-950/60 dark:text-amber-300 dark:border-amber-800/70'
                                                : hasOwner
                                                ? 'bg-emerald-50 text-emerald-700 border border-emerald-200/90 dark:bg-emerald-950/60 dark:text-emerald-300 dark:border-emerald-800/70'
                                                : 'bg-slate-100 text-slate-600 border border-slate-200 dark:bg-slate-800 dark:text-slate-400 dark:border-slate-700'
                                            }`}
                                          >
                                            {ownerTag}
                                          </span>
                                        </button>
                                      );
                                    })}
                                  </div>

                                  {Boolean(activeContact.owner_user_id) && !activeContact.is_group && (
                                    <label className="px-3 py-2 bg-[#EEF2F6]/85 dark:bg-[#1E293B]/90 border-t border-[#CBD5E1]/70 dark:border-[#2A364F] flex items-center gap-2 cursor-pointer select-none hover:bg-[#E2E8F0]/70 dark:hover:bg-[#263349] transition-colors">
                                      <input
                                        type="checkbox"
                                        checked={poolReleaseOwner}
                                        onChange={(e) => setPoolReleaseOwner(e.target.checked)}
                                        className="rounded border-[#CBD5E1] dark:border-[#334155] text-[#2563EB] focus:ring-[#2563EB]"
                                      />
                                      <span className="text-[11px] text-[#475569] dark:text-[#CBD5E1] leading-snug">
                                        同时释放坐席归属（针对重点 / 有效 / 待培育池）
                                      </span>
                                    </label>
                                  )}
                                </div>
                              </div>
                            )}
                          </div>

                          {user?.role === 'admin' && teamUsers.length > 0 && (
                            <SelectField
                              compact
                              value={activeContact.owner_user_id || ''}
                              onChange={(e) => {
                                const val = Number(e.target.value);
                                if (val > 0) handleTransfer(val);
                              }}
                            >
                              {!activeContact.owner_user_id && (
                                <option value="">未指派负责人（选择坐席指派）</option>
                              )}
                              {teamUsers.map((u) => (
                                <option key={u.id} value={u.id}>
                                  {activeContact.is_group ? '主负责人' : '负责人'}：{u.display_name} ({u.username})
                                </option>
                              ))}
                            </SelectField>
                          )}

                          {activeContact.is_group && (
                            <div
                              ref={collabMenuRef}
                              className="relative pt-2 border-t border-[#E2E8F0]/80 dark:border-[#222B3C] space-y-2 text-xs"
                            >
                              <div className="flex items-center justify-between gap-2">
                                <div className="min-w-0">
                                  <span className="font-semibold text-[#334155] dark:text-[#E2E8F0]">
                                    共同可见协作成员
                                    {groupParticipantIds.length > 0 ? ` (${groupParticipantIds.length})` : ''}
                                  </span>
                                  <span className="ml-1.5 text-[11px] text-[#94A3B8]">
                                    管理员默认全可见
                                  </span>
                                </div>
                                {canManageGroupCollabs && (
                                  <button
                                    type="button"
                                    disabled={collabSaving}
                                    onClick={() => setCollabMenuOpen((v) => !v)}
                                    className="px-2 py-0.5 rounded-md border border-[#E2E8F0] dark:border-[#28354C] bg-white dark:bg-[#121826] text-[11px] font-medium text-[#2563EB] dark:text-[#60A5FA] hover:border-[#2563EB] inline-flex items-center gap-1 transition-colors shrink-0"
                                  >
                                    <UserPlus className="w-3 h-3" />
                                    <span>{collabSaving ? '保存中...' : '管理成员'}</span>
                                  </button>
                                )}
                              </div>

                              <div className="flex flex-wrap gap-1.5">
                                {activeContact.owner_user_id && (
                                  <span className="inline-flex items-center gap-1 px-2 py-0.5 rounded-md bg-blue-50 dark:bg-blue-950/50 border border-blue-200 dark:border-blue-800/70 text-[11px] font-medium text-[#1D4ED8] dark:text-[#93C5FD]">
                                    <span>{activeOwnerName}</span>
                                    <span className="text-[10px] opacity-80">· 主负责</span>
                                    {groupPrivJoinedIds.includes(activeContact.owner_user_id) && (
                                      <span className="text-[10px] text-emerald-600 dark:text-emerald-400">
                                        (私号在群)
                                      </span>
                                    )}
                                  </span>
                                )}

                                {groupCollaborators.map((cl) => (
                                  <span
                                    key={cl.user_id}
                                    title={
                                      cl.is_manual && cl.is_private_in
                                        ? '已勾选协作，且个人私号在群内'
                                        : cl.is_private_in
                                        ? '个人私号在群内，自动获得协同可见'
                                        : '由管理员/主负责人勾选协作成员'
                                    }
                                    className={`inline-flex items-center gap-1 px-2 py-0.5 rounded-md border text-[11px] font-medium ${
                                      cl.is_private_in
                                        ? 'bg-emerald-50 dark:bg-emerald-950/45 border-emerald-200 dark:border-emerald-800/70 text-emerald-700 dark:text-emerald-300'
                                        : 'bg-indigo-50 dark:bg-indigo-950/45 border-indigo-200 dark:border-indigo-800/70 text-indigo-700 dark:text-indigo-300'
                                    }`}
                                  >
                                    <span>{cl.display_name}</span>
                                    <span className="text-[10px] opacity-80">
                                      {cl.is_manual && cl.is_private_in
                                        ? '· 勾选+私号'
                                        : cl.is_private_in
                                        ? '· 私号在群'
                                        : '· 协同'}
                                    </span>
                                    {canManageGroupCollabs && cl.is_manual && (
                                      <button
                                        type="button"
                                        disabled={collabSaving}
                                        onClick={() =>
                                          handleSaveGroupCollaborators(
                                            groupCollabUserIds.filter((id) => id !== cl.user_id)
                                          )
                                        }
                                        className="ml-0.5 text-current opacity-65 hover:opacity-100"
                                        title={`移除协作成员 ${cl.display_name}`}
                                      >
                                        <X className="w-2.5 h-2.5" />
                                      </button>
                                    )}
                                  </span>
                                ))}
                              </div>

                              {!activeContact.owner_user_id ? (
                                <p className="text-[11px] text-[#64748B] dark:text-[#94A3B8] leading-relaxed">
                                  {user?.role === 'admin'
                                    ? '当前在待分配公海（全体坐席可见）；指派负责人或勾选成员后，仅指定成员可见。'
                                    : '当前在待分配公海；接入成为主负责人后，可勾选其他同事共同看群协作。'}
                                </p>
                              ) : (
                                groupCollaborators.length === 0 && (
                                  <p className="text-[11px] text-[#94A3B8] dark:text-[#64748B]">
                                    暂无额外协作成员（除管理员外，仅主负责人可见）
                                  </p>
                                )
                              )}

                              {collabMenuOpen && canManageGroupCollabs && (
                                <div className="absolute left-0 right-0 top-full mt-1.5 rounded-xl ui-float p-2 z-30 space-y-1.5">
                                  <div className="px-1.5 py-0.5 flex items-center justify-between text-[11px] font-semibold text-[#64748B] dark:text-[#94A3B8]">
                                    <span>勾选共同看群坐席</span>
                                    {!activeContact.owner_user_id && (
                                      <span className="font-normal text-[#2563EB]">
                                        首位将设为主负责
                                      </span>
                                    )}
                                  </div>
                                  {(() => {
                                    const candidates = teamUsers.filter(
                                      (u) =>
                                        u.role !== 'admin' &&
                                        u.id !== activeContact.owner_user_id
                                    );
                                    if (candidates.length === 0) {
                                      return (
                                        <div className="px-2 py-2 text-[11px] text-[#94A3B8] text-center">
                                          暂无其他在岗业务坐席可勾选
                                        </div>
                                      );
                                    }
                                    return (
                                      <div className="max-h-44 overflow-y-auto space-y-0.5">
                                        {candidates.map((u) => {
                                          const checked = groupCollabUserIds.includes(u.id);
                                          const privIn = groupPrivJoinedIds.includes(u.id);
                                          return (
                                            <button
                                              key={u.id}
                                              type="button"
                                              disabled={collabSaving}
                                              onClick={() => {
                                                const nextIds = checked
                                                  ? groupCollabUserIds.filter((id) => id !== u.id)
                                                  : [...groupCollabUserIds, u.id];
                                                void handleSaveGroupCollaborators(nextIds);
                                              }}
                                              className={`w-full px-2 py-1.5 rounded-lg text-left flex items-center justify-between gap-2 transition-colors ${
                                                checked
                                                  ? 'bg-[#EFF6FF] dark:bg-[#1E3A8A]/35 text-[#1D4ED8] dark:text-[#93C5FD]'
                                                  : 'hover:bg-[#F8FAFC] dark:hover:bg-[#192234] text-[#334155] dark:text-[#CBD5E1]'
                                              }`}
                                            >
                                              <div className="flex items-center gap-2 min-w-0">
                                                <span
                                                  className={`w-3.5 h-3.5 rounded border flex items-center justify-center shrink-0 ${
                                                    checked
                                                      ? 'bg-[#2563EB] border-[#2563EB] text-white'
                                                      : 'border-[#CBD5E1] dark:border-[#475569] bg-white dark:bg-[#0D121D]'
                                                  }`}
                                                >
                                                  {checked && <Check className="w-2.5 h-2.5" />}
                                                </span>
                                                <span className="truncate font-medium">
                                                  {u.display_name}
                                                </span>
                                                <span className="text-[10.5px] text-[#94A3B8] truncate">
                                                  ({u.username})
                                                </span>
                                              </div>
                                              {privIn && (
                                                <span className="shrink-0 px-1.5 py-0.5 rounded bg-emerald-50 dark:bg-emerald-950/60 text-emerald-700 dark:text-emerald-300 text-[10px] font-medium">
                                                  私号在群
                                                </span>
                                              )}
                                            </button>
                                          );
                                        })}
                                      </div>
                                    );
                                  })()}
                                </div>
                              )}
                            </div>
                          )}

                          <div className="pt-2 border-t border-[#E2E8F0]/80 dark:border-[#222B3C] space-y-1.5 text-xs">
                            {(hasWabaApi || sendableChannels.some((c) => c.channel_type === 'waba_api')) && (
                              <div className="flex items-center justify-between gap-2">
                                <span className="text-[#64748B] dark:text-[#94A3B8]">
                                  官方 Cloud API
                                </span>
                                <Badge variant={hasWabaApi ? 'emerald' : 'neutral'}>
                                  {hasWabaApi ? '已建联 · 24h 窗口' : '未建联'}
                                </Badge>
                              </div>
                            )}

                            <div className="flex items-center justify-between gap-2">
                              <span className="text-[#64748B] dark:text-[#94A3B8]">
                                团队公共主号
                              </span>
                              <Badge variant={hasSharedMain ? 'emerald' : 'neutral'}>
                                {activeContact.is_group
                                  ? hasSharedMain
                                    ? '已入群'
                                    : '未入群'
                                  : hasSharedMain
                                  ? '已建联'
                                  : '未建联'}
                              </Badge>
                            </div>

                            <div className="flex items-center justify-between gap-2">
                              <span className="text-[#64748B] dark:text-[#94A3B8]">
                                销售个人私号
                              </span>
                              {activeContact.is_group ? (
                                <Badge variant={hasPrivateChannel ? 'emerald' : 'neutral'}>
                                  {hasPrivateChannel ? '已入群' : '未入群'}
                                </Badge>
                              ) : hasPrivateChannel ? (
                                <Badge variant="emerald">已关联</Badge>
                              ) : (
                                <div className="flex items-center gap-1.5">
                                  <Badge variant="amber">待关联</Badge>
                                  <button
                                    type="button"
                                    onClick={handleFillPrivateIntroSnippet}
                                    className="px-2 py-0.5 rounded bg-[#2563EB] hover:bg-[#1D4ED8] text-white text-xs font-medium transition-colors"
                                  >
                                    引流话术
                                  </button>
                                </div>
                              )}
                            </div>
                          </div>
                        </div>

                        {identities.length > 0 && (
                          <div>
                            <button
                              type="button"
                              onClick={() => setJidExpandOpen((v) => !v)}
                              className="w-full flex items-center justify-between text-xs text-[#64748B] hover:text-[#2563EB] py-0.5"
                            >
                              <span className="inline-flex items-center gap-1">
                                <ArrowRightLeft className="w-3 h-3" />
                                <span>底层多通道身份图谱 ({identities.length})</span>
                              </span>
                              {jidExpandOpen ? (
                                <ChevronUp className="w-3.5 h-3.5" />
                              ) : (
                                <ChevronDown className="w-3.5 h-3.5" />
                              )}
                            </button>
                            {jidExpandOpen && (
                              <div className="mt-1.5 space-y-1">
                                {identities.map((idItem) => (
                                  <div
                                    key={idItem.id}
                                    className="px-2 py-1 rounded bg-[#F8FAFC] dark:bg-[#0D121D] font-mono text-xs text-[#475569] dark:text-[#94A3B8] truncate"
                                    title={idItem.id_value}
                                  >
                                    {idItem.id_type === 'wa_group'
                                      ? 'GROUP'
                                      : idItem.id_type === 'lid_jid'
                                      ? 'LID'
                                      : 'PN'}{' '}
                                    · {idItem.id_value}
                                  </div>
                                ))}
                              </div>
                            )}
                          </div>
                        )}
                      </div>
                    )}
                  </div>

                  {/* 分段 2：结构化基础信息 */}
                  <div className="space-y-2.5 pb-3 border-b border-[#E2E8F0] dark:border-[#222B3C]">
                    <button
                      type="button"
                      onClick={() => toggleSection('basic')}
                      className="w-full flex items-center justify-between text-left"
                    >
                      <span className="flex items-center gap-2 text-xs font-semibold text-[#0F172A] dark:text-white">
                        <span className="w-1 h-3.5 rounded-full bg-[#2563EB]" />
                        <span>{activeContact.is_group ? '群组详情' : '基础信息'}</span>
                      </span>
                      {accOpen.basic ? (
                        <ChevronDown className="w-3.5 h-3.5 text-[#94A3B8]" />
                      ) : (
                        <ChevronRight className="w-3.5 h-3.5 text-[#94A3B8]" />
                      )}
                    </button>

                    {accOpen.basic &&
                      (activeContact.is_group ? (
                        <div className="space-y-2 text-xs">
                          <div className="flex items-center justify-between gap-2">
                            <span className="text-[#64748B] dark:text-[#94A3B8] shrink-0">
                              群组标识
                            </span>
                            {activeContact.group_jid ? (
                              activeContact.group_jid.includes('*') ? (
                                <span
                                  title="群组标识已受管理员脱敏策略保护"
                                  className="font-mono text-[#64748B] dark:text-[#94A3B8] truncate"
                                >
                                  {activeContact.group_jid}
                                </span>
                              ) : (
                                <button
                                  type="button"
                                  onClick={() => copyText(activeContact.group_jid!, '群组 JID')}
                                  className="font-mono text-[#0F172A] dark:text-[#E2E8F0] hover:text-[#2563EB] truncate max-w-[180px]"
                                  title={activeContact.group_jid}
                                >
                                  {activeContact.group_jid}
                                </button>
                              )
                            ) : (
                              <span className="text-[#94A3B8]">--</span>
                            )}
                          </div>

                          <div className="flex items-center justify-between gap-2">
                            <span className="text-[#64748B] dark:text-[#94A3B8] shrink-0">
                              群成员数
                            </span>
                            <span className="font-mono text-[#0F172A] dark:text-[#E2E8F0]">
                              {activeContact.member_count
                                ? `${activeContact.member_count} 人`
                                : '消息自动同步'}
                            </span>
                          </div>

                          <div className="space-y-1">
                            <span className="text-[#64748B] dark:text-[#94A3B8] block">
                              群公告 / 简介
                            </span>
                            <div className="px-2.5 py-2 rounded-lg bg-[#F8FAFC] dark:bg-[#151E30] text-[#334155] dark:text-[#CBD5E1] leading-relaxed break-words">
                              {activeContact.group_topic || '暂无群公告'}
                            </div>
                          </div>
                        </div>
                      ) : (
                        <div className="space-y-2 text-xs">
                        <div className="flex items-center justify-between gap-2">
                          <span className="text-[#64748B] dark:text-[#94A3B8] inline-flex items-center gap-1.5 shrink-0">
                            <Phone className="w-3.5 h-3.5" />
                            <span>手机</span>
                          </span>
                          {activeContact.primary_phone ? (
                            <button
                              type="button"
                              onClick={() => copyText(activeContact.primary_phone, '客户手机')}
                              className="font-mono text-[#0F172A] dark:text-[#E2E8F0] hover:text-[#2563EB] truncate"
                              title="点击复制手机号"
                            >
                              {activeContact.primary_phone}
                            </button>
                          ) : (
                            <span className="text-[#94A3B8]">--</span>
                          )}
                        </div>


                        <div className="flex items-center justify-between gap-2">
                          <span className="text-[#64748B] dark:text-[#94A3B8] inline-flex items-center gap-1.5 shrink-0">
                            <Mail className="w-3.5 h-3.5" />
                            <span>邮箱</span>
                          </span>
                          {editingEmail ? (
                            <div className="flex items-center gap-1 flex-1 justify-end min-w-0">
                              <input
                                type="email"
                                autoFocus
                                value={emailDraft}
                                onChange={(e) => setEmailDraft(e.target.value)}
                                onKeyDown={(e) => {
                                  if (e.key === 'Enter') saveEmail();
                                  if (e.key === 'Escape') {
                                    setEmailDraft(activeContact.email || '');
                                    setEditingEmail(false);
                                  }
                                }}
                                placeholder="name@company.com"
                                className="w-36 h-6.5 px-2 rounded border border-[#2563EB] bg-white dark:bg-[#0D121D] text-xs text-[#0F172A] dark:text-white focus:outline-none"
                              />
                              <button
                                type="button"
                                onClick={saveEmail}
                                className="h-6.5 px-2 rounded bg-[#2563EB] text-white text-xs font-medium"
                              >
                                存
                              </button>
                            </div>
                          ) : isEmailMasked ? (
                            <span
                              title="号码/邮箱已被管理员脱敏保护"
                              className="font-mono text-[#64748B] dark:text-[#94A3B8] truncate"
                            >
                              {activeContact.email}
                            </span>
                          ) : (
                            <button
                              type="button"
                              onClick={() => {
                                setEmailDraft(activeContact.email || '');
                                setEditingEmail(true);
                              }}
                              className="text-[#0F172A] dark:text-[#E2E8F0] hover:text-[#2563EB] truncate max-w-[180px]"
                              title="点击补充或修改客户邮箱"
                            >
                              {activeContact.email || '点击补充邮箱...'}
                            </button>
                          )}
                        </div>

                        <div className="flex items-center justify-between gap-2">
                          <span className="text-[#64748B] dark:text-[#94A3B8] inline-flex items-center gap-1.5 shrink-0">
                            <Languages className="w-3.5 h-3.5" />
                            <span>识别语种</span>
                          </span>
                          <span className="text-[#0F172A] dark:text-[#E2E8F0] truncate">
                            {inferDisplayLanguage(activeContact.country_code, activeContact.primary_phone)}
                          </span>
                        </div>

                        <div className="flex items-center justify-between gap-2">
                          <span className="text-[#64748B] dark:text-[#94A3B8] inline-flex items-center gap-1.5 shrink-0">
                            <Globe2 className="w-3.5 h-3.5" />
                            <span>国家 / 地区</span>
                          </span>
                          <span className="text-[#0F172A] dark:text-[#E2E8F0] truncate">
                            {formatCountryNameZh(activeContact.country_code) || '待识别'}
                          </span>
                        </div>

                        <div className="flex items-center justify-between gap-2">
                          <span className="text-[#64748B] dark:text-[#94A3B8] inline-flex items-center gap-1.5 shrink-0">
                            <Clock className="w-3.5 h-3.5" />
                            <span>当地作息</span>
                          </span>
                          <span
                            title={compass.statusLabel}
                            className="font-mono text-[#0F172A] dark:text-[#E2E8F0] truncate"
                          >
                            {compass.timeStr !== '--:--'
                              ? `${compass.timeStr} · ${compass.isAwake ? '工作时段' : '休息时段'}`
                              : '纯隐私进线'}
                          </span>
                        </div>
                      </div>
                      ))}
                  </div>

                  {/* 分段 3：固定备注（自动防抖云存，支持气泡摘录写入） */}
                  <div className="space-y-2 pb-3 border-b border-[#E2E8F0] dark:border-[#222B3C]">
                    <div className="flex items-center justify-between">
                      <button
                        type="button"
                        onClick={() => toggleSection('notes')}
                        className="flex items-center gap-2 text-xs font-semibold text-[#0F172A] dark:text-white"
                      >
                        <span className="w-1 h-3.5 rounded-full bg-[#2563EB]" />
                        <span className="inline-flex items-center gap-1">
                          <StickyNote className="w-3.5 h-3.5 text-[#64748B]" />
                          <span>固定备注</span>
                        </span>
                      </button>
                      <span className="text-xs text-[#94A3B8]">
                        {notesSaveState === 'saving'
                          ? '保存中...'
                          : notesSaveState === 'saved'
                          ? '已保存'
                          : '实时云存'}
                      </span>
                    </div>

                    {accOpen.notes && (
                      <textarea
                        rows={3}
                        disabled={composerSwitching}
                        value={notesDraft}
                        onChange={(e) => handleNotesChange(e.target.value)}
                        onBlur={() => {
                          if (
                            syncedActiveContact &&
                            notesDraft !== (syncedActiveContact.notes || '')
                          ) {
                            if (notesDebounceRef.current) {
                              window.clearTimeout(notesDebounceRef.current);
                            }
                            persistNotes(syncedActiveContact.id, notesDraft);
                          }
                        }}
                        placeholder="常驻客户画像：公司名称、采购品类、MOQ、目的港等，或点击对话气泡「摘录备注」自动写入..."
                        className="w-full p-2.5 text-xs leading-relaxed rounded-lg border border-transparent bg-[#F8FAFC] dark:bg-[#151E30] focus:bg-white dark:focus:bg-[#0D121D] text-[#0F172A] dark:text-[#F1F5F9] placeholder:text-[#94A3B8] focus:outline-none focus:border-[#2563EB] resize-y"
                      />
                    )}
                  </div>

                  {/* 分段 4：访客业务标签（纯字典规范） */}
                  <div className="space-y-2 pb-1">
                    <div className="flex items-center justify-between gap-2">
                      <button
                        type="button"
                        onClick={() => toggleSection('tags')}
                        className="flex items-center gap-2 text-xs font-semibold text-[#0F172A] dark:text-white"
                      >
                        <span className="w-1 h-3.5 rounded-full bg-[#2563EB]" />
                        <span className="inline-flex items-center gap-1">
                          <Tag className="w-3.5 h-3.5 text-[#64748B]" />
                          <span>{activeContact.is_group ? '群组标签' : '访客标签'}</span>
                        </span>
                      </button>

                      <div className="flex items-center gap-1.5 shrink-0">
                        <span className="font-mono text-xs text-[#94A3B8]">
                          {(activeContact.tags || []).length}/12
                        </span>
                        <div ref={headerTagMenuRef} className="relative">
                          <button
                            type="button"
                            onClick={() => {
                              setAccOpen((prev) => ({ ...prev, tags: true }));
                              setHeaderTagMenuOpen((v) => !v);
                              setTagSearchQuery('');
                            }}
                            className="text-xs font-medium text-[#2563EB] dark:text-[#60A5FA] hover:underline"
                          >
                            + 贴标
                          </button>

                          {headerTagMenuOpen && (
                            <div className="absolute right-0 top-full mt-1.5 w-64 rounded-xl ui-float p-2 z-40 space-y-2">
                              <div className="relative">
                                <Search className="w-3.5 h-3.5 text-[#94A3B8] absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none" />
                                <input
                                  type="text"
                                  autoFocus
                                  value={tagSearchQuery}
                                  onChange={(e) => setTagSearchQuery(e.target.value)}
                                  placeholder={
                                    user?.role === 'admin'
                                      ? '搜索或输入新标签入字典...'
                                      : '搜索企业业务标签...'
                                  }
                                  className="w-full h-7.5 pl-8 pr-2.5 text-xs rounded-lg border border-[#CBD5E1]/90 dark:border-[#2A3548] bg-[#F8FAFC] dark:bg-[#0D121D] text-[#0F172A] dark:text-white placeholder:text-[#94A3B8] focus:outline-none focus:border-[#2563EB]"
                                />
                              </div>

                              <div className="max-h-48 overflow-y-auto space-y-0.5">
                                {tagDict
                                  .filter(
                                    (tg) =>
                                      !tagSearchQuery.trim() ||
                                      tg.label
                                        .toLowerCase()
                                        .includes(tagSearchQuery.trim().toLowerCase())
                                  )
                                  .map((tg) => {
                                    const checked = (activeContact.tags || []).includes(tg.label);
                                    const cm = getColorMeta(tg.color);
                                    return (
                                      <button
                                        key={tg.label}
                                        type="button"
                                        onClick={() => handleToggleTag(tg.label)}
                                        className={`w-full h-8 px-2.5 rounded-lg text-xs flex items-center justify-between gap-2 transition-colors ${
                                          checked
                                            ? 'bg-[#EFF6FF] dark:bg-[#1E3A8A]/35 text-[#2563EB] dark:text-[#60A5FA] font-semibold'
                                            : 'text-[#334155] dark:text-[#CBD5E1] hover:bg-[#F8FAFC] dark:hover:bg-[#192234]'
                                        }`}
                                      >
                                        <span className="flex items-center gap-2 min-w-0">
                                          <span
                                            className={`w-2 h-2 rounded-full shrink-0 ${cm.dotClass}`}
                                          />
                                          <span className="truncate">{tg.label}</span>
                                        </span>
                                        {checked && (
                                          <Check className="w-3.5 h-3.5 text-[#2563EB] dark:text-[#60A5FA] shrink-0" />
                                        )}
                                      </button>
                                    );
                                  })}
                              </div>

                              {user?.role === 'admin' &&
                                tagSearchQuery.trim() &&
                                !tagDict.some(
                                  (t) =>
                                    t.label.toLowerCase() === tagSearchQuery.trim().toLowerCase()
                                ) && (
                                  <div className="p-2 rounded-lg bg-[#F8FAFC] dark:bg-[#0E1422] border border-[#E2E8F0] dark:border-[#222B3C] space-y-2">
                                    <div className="flex items-center justify-between gap-1">
                                      <span className="text-xs text-[#64748B]">配色：</span>
                                      <div className="flex items-center gap-1">
                                        {DICT_COLOR_OPTIONS.map((opt) => (
                                          <button
                                            key={opt.value}
                                            type="button"
                                            title={opt.name}
                                            onClick={() => setNewDictTagColor(opt.value)}
                                            className={`w-4 h-4 rounded-full ${opt.swatchClass} ${
                                              newDictTagColor === opt.value
                                                ? 'ring-2 ring-offset-1 ring-[#0F172A] dark:ring-white scale-110'
                                                : 'opacity-65 hover:opacity-100'
                                            }`}
                                          />
                                        ))}
                                      </div>
                                    </div>
                                    <button
                                      type="button"
                                      disabled={creatingDictTag}
                                      onClick={handleQuickCreateDictTagAndApply}
                                      className="w-full h-7.5 px-2.5 rounded-lg bg-[#2563EB] hover:bg-[#1D4ED8] text-white text-xs font-medium inline-flex items-center justify-center gap-1 transition-colors"
                                    >
                                      <Plus className="w-3.5 h-3.5" />
                                      <span className="truncate">
                                        入字典并贴标「{tagSearchQuery.trim()}」
                                      </span>
                                    </button>
                                  </div>
                                )}

                              {user?.role === 'admin' && (
                                <>
                                  <div className="border-t border-[#F1F5F9] dark:border-[#222B3C]" />
                                  <button
                                    type="button"
                                    onClick={() => {
                                      setHeaderTagMenuOpen(false);
                                      openDictModal('tags');
                                    }}
                                    className="w-full h-7.5 px-2 rounded-lg text-xs font-medium text-[#64748B] hover:text-[#2563EB] hover:bg-[#F8FAFC] dark:hover:bg-[#192234] flex items-center gap-1.5 transition-colors"
                                  >
                                    <Settings2 className="w-3.5 h-3.5" />
                                    <span>配置标签字典...</span>
                                  </button>
                                </>
                              )}
                            </div>
                          )}
                        </div>
                      </div>
                    </div>

                    {accOpen.tags &&
                      ((activeContact.tags || []).length > 0 ? (
                        <div className="flex flex-wrap gap-1.5">
                          {(activeContact.tags || []).map((t) => (
                            <span
                              key={t}
                              className={`inline-flex items-center gap-1 px-2 py-0.5 rounded-md border text-xs font-medium ${resolveTagPillClass(
                                t,
                                tagDict
                              )}`}
                            >
                              <span>{t}</span>
                              <button
                                type="button"
                                onClick={() => handleToggleTag(t)}
                                className="opacity-65 hover:opacity-100"
                                title="移除标签"
                              >
                                <X className="w-3 h-3" />
                              </button>
                            </span>
                          ))}
                        </div>
                      ) : (
                        <p className="text-xs text-[#94A3B8]">暂未贴标，点击「+ 贴标」快速勾选</p>
                      ))}
                  </div>

                    </div>
                  ) : (
                    <div className="flex-1 min-h-0 flex flex-col">
                      {/* 顶部筛选胶囊栏 */}
                      <div className="shrink-0 px-3.5 py-2.5 border-b border-[#F1F5F9] dark:border-[#1E2738] bg-[#F8FAFC]/70 dark:bg-[#0E1422]/60 flex flex-wrap items-center gap-1.5">
                        {(
                          [
                            {
                              key: 'all',
                              label: '全部',
                              count: followUpCounts.all,
                              activeClass:
                                'border-[#93C5FD] bg-[#EFF6FF] dark:bg-[#1E3A8A]/40 dark:border-[#2563EB]/60 text-[#2563EB] dark:text-[#60A5FA] font-semibold',
                            },
                            {
                              key: 'manual',
                              label: '跟进小记',
                              count: followUpCounts.manual,
                              activeClass:
                                'border-[#93C5FD] bg-[#EFF6FF] dark:bg-[#1E3A8A]/40 dark:border-[#2563EB]/60 text-[#1D4ED8] dark:text-[#93C5FD] font-semibold',
                            },
                            {
                              key: 'whisper',
                              label: '内部批注',
                              count: followUpCounts.whisper,
                              activeClass:
                                'border-amber-300 bg-amber-50 dark:bg-amber-950/45 dark:border-amber-700/70 text-amber-800 dark:text-amber-300 font-semibold',
                            },
                            {
                              key: 'system',
                              label: '系统流转',
                              count: followUpCounts.system,
                              activeClass:
                                'border-slate-300 bg-slate-200/70 dark:bg-slate-800 dark:border-slate-600 text-slate-800 dark:text-slate-200 font-semibold',
                            },
                          ] as {
                            key: FollowUpFilterType;
                            label: string;
                            count: number;
                            activeClass: string;
                          }[]
                        ).map((ft) => {
                          const selected = followUpFilter === ft.key;
                          return (
                            <button
                              key={ft.key}
                              type="button"
                              onClick={() => setFollowUpFilter(ft.key)}
                              className={`px-2 py-1 rounded-md border text-[11.5px] leading-none inline-flex items-center gap-1 transition-colors ${
                                selected
                                  ? ft.activeClass
                                  : 'border-[#E2E8F0] dark:border-[#263246] bg-white dark:bg-[#151D2C] text-[#64748B] dark:text-[#94A3B8] hover:text-[#0F172A] dark:hover:text-white'
                              }`}
                            >
                              <span>{ft.label}</span>
                              {(selected || ft.key === 'all' || ft.count > 0) && (
                                <span className="font-mono text-[10.5px] opacity-80">
                                  {ft.count}
                                </span>
                              )}
                            </button>
                          );
                        })}
                      </div>

                      {/* 全高独立滚动记录列表 */}
                      <div className="flex-1 min-h-0 overflow-y-auto px-3.5 py-3 space-y-2.5">
                        {filteredFollowUps.map((fu) => {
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
                                    {formatFollowUpTime(fu.created_at)}
                                  </span>
                                </div>
                              </div>
                            );
                          }

                          const optWhisper =
                            fu.id < 0 ? activeOptimisticWhisperMap.get(fu.id) : undefined;
                          const isFailed = optWhisper?.status === 'failed';
                          const isSending = optWhisper?.status === 'sending';
                          const isWhisper = fu.entry_type === 'whisper';

                          return (
                            <div
                              key={optWhisper?.clientKey || fu.id}
                              className={`rounded-xl border p-3 space-y-2 ${
                                isFailed
                                  ? 'border-rose-300 dark:border-rose-800/80 bg-rose-50/85 dark:bg-rose-950/35'
                                  : isWhisper
                                  ? 'border-amber-200/90 bg-amber-50/65 dark:border-amber-800/65 dark:bg-amber-950/30'
                                  : 'border-[#E2E8F0] dark:border-[#222B3C] bg-[#F8FAFC]/90 dark:bg-[#0D121D]/90'
                              }`}
                            >
                              <p className="text-[13px] font-medium text-[#0F172A] dark:text-[#F8FAFC] leading-relaxed whitespace-pre-wrap break-words">
                                {fu.content}
                              </p>

                              <div className="flex items-center justify-between gap-2 text-[11px] text-[#94A3B8] dark:text-[#64748B]">
                                <div className="flex items-center gap-1.5 min-w-0">
                                  <span
                                    className={`inline-flex items-center gap-1 shrink-0 ${
                                      isFailed
                                        ? 'text-rose-600 dark:text-rose-400 font-medium'
                                        : isWhisper
                                        ? 'text-amber-700/85 dark:text-amber-400/85 font-medium'
                                        : 'text-[#64748B] dark:text-[#94A3B8]'
                                    }`}
                                  >
                                    {isFailed ? (
                                      <AlertCircle className="w-3 h-3 shrink-0" />
                                    ) : isWhisper ? (
                                      <Lock className="w-3 h-3 shrink-0" />
                                    ) : (
                                      <FileText className="w-3 h-3 opacity-75 shrink-0" />
                                    )}
                                    <span>
                                      {isFailed
                                        ? '写入失败'
                                        : isWhisper
                                        ? '内部批注'
                                        : '跟进小记'}
                                    </span>
                                  </span>
                                  <span className="opacity-50 shrink-0">·</span>
                                  <span className="truncate">
                                    {fu.author_name || (isWhisper ? '团队成员' : '业务坐席')}
                                  </span>
                                </div>

                                <span className="font-mono shrink-0 inline-flex items-center gap-1">
                                  {isSending ? (
                                    <span className="text-amber-600 dark:text-amber-400 inline-flex items-center gap-1">
                                      <Loader2 className="w-3 h-3 animate-spin" />
                                      <span>写入中</span>
                                    </span>
                                  ) : (
                                    formatFollowUpTime(fu.created_at)
                                  )}
                                </span>
                              </div>

                              {isFailed && optWhisper && (
                                <div className="flex flex-wrap items-center justify-between gap-1.5 pt-1 border-t border-rose-200/80 dark:border-rose-900/60 text-[11px]">
                                  <span className="text-rose-600 dark:text-rose-300 truncate max-w-[140px]">
                                    {optWhisper.errorReason || '写入失败'}
                                  </span>
                                  <div className="flex items-center gap-2 shrink-0">
                                    <button
                                      type="button"
                                      onClick={() => handleRetryOptimisticWhisper(fu.id)}
                                      className="text-rose-600 hover:text-rose-700 dark:text-rose-400 font-medium"
                                    >
                                      重试
                                    </button>
                                    <button
                                      type="button"
                                      onClick={() => handleReEditOptimisticWhisper(fu.id)}
                                      className="text-[#475569] hover:text-[#0F172A] dark:text-[#CBD5E1] dark:hover:text-white"
                                    >
                                      重编
                                    </button>
                                    <button
                                      type="button"
                                      onClick={() => handleDismissOptimisticWhisper(fu.id)}
                                      className="text-[#94A3B8] hover:text-rose-600"
                                    >
                                      移除
                                    </button>
                                  </div>
                                </div>
                              )}
                            </div>
                          );
                        })}

                        {mergedFollowUps.length === 0 ? (
                          <div className="py-12 px-4 text-center space-y-2">
                            <div className="w-9 h-9 rounded-xl bg-[#F1F5F9] dark:bg-[#192234] text-[#94A3B8] flex items-center justify-center mx-auto">
                              <History className="w-4 h-4" />
                            </div>
                            <p className="text-xs text-[#94A3B8] leading-relaxed">
                              暂无跟进小记、内部批注或流转日志，可在聊天输入框切换添加
                            </p>
                          </div>
                        ) : (
                          filteredFollowUps.length === 0 && (
                            <div className="py-10 px-4 text-center space-y-2.5">
                              <p className="text-xs text-[#94A3B8]">
                                {followUpFilter === 'manual'
                                  ? '暂无跟进小记，可在聊天输入框切换添加'
                                  : '当前筛选分类下暂无记录'}
                              </p>
                              <button
                                type="button"
                                onClick={() => setFollowUpFilter('all')}
                                className="px-3 py-1 rounded-lg border border-[#E2E8F0] dark:border-[#2A3548] bg-white dark:bg-[#192234] text-xs font-medium text-[#2563EB] dark:text-[#60A5FA] hover:border-[#2563EB]/60 transition-colors"
                              >
                                查看全部记录 ({followUpCounts.all})
                              </button>
                            </div>
                          )
                        )}
                      </div>
                    </div>
                  )}
                </aside>
              )}
            </div>
          </>
        ) : (
          <div className="flex-1 flex flex-col items-center justify-center p-8 text-center bg-[#F8FAFC] dark:bg-[#0D121D]">
            <div className="w-12 h-12 rounded-2xl bg-[#EFF6FF] dark:bg-[#1E3A8A]/35 text-[#2563EB] dark:text-[#60A5FA] flex items-center justify-center mb-3">
              <Languages className="w-6 h-6" />
            </div>
            <h3 className="text-[15px] font-semibold text-[#0F172A] dark:text-white">
              选择左侧会话开始双语沟通
            </h3>
            <p className="text-xs text-[#64748B] dark:text-[#94A3B8] mt-1 max-w-sm leading-relaxed">
              支持跨多个 WhatsApp 号码自动归并同一海外买家，内置 AI 实时母语互译、截图/报价单直发与非白名单收款阻断。
            </p>
          </div>
        )}
      </div>

      {/* 轻量正式建档入驻 CRM 弹窗 */}
      {enrollModalOpen && activeContact && (
        <div
          onClick={() => setEnrollModalOpen(false)}
          className="fixed inset-0 z-[110] bg-slate-900/45 backdrop-blur-[1px] flex items-center justify-center p-4"
        >
          <form
            onClick={(e) => e.stopPropagation()}
            onSubmit={handleConfirmEnrollCrm}
            className="w-full max-w-md rounded-2xl bg-white dark:bg-[#121826] border border-[#E2E8F0] dark:border-[#222B3C] shadow-2xl overflow-hidden"
          >
            <div className="px-5 py-4 border-b border-[#E2E8F0] dark:border-[#222B3C] bg-[#F8FAFC] dark:bg-[#0D121D] flex items-center justify-between gap-2">
              <div className="flex items-center gap-2 min-w-0">
                <div className="w-7 h-7 rounded-lg bg-[#EFF6FF] dark:bg-[#1E3A8A]/40 text-[#2563EB] dark:text-[#60A5FA] flex items-center justify-center shrink-0">
                  <UserPlus className="w-4 h-4" />
                </div>
                <span className="text-sm font-semibold text-[#0F172A] dark:text-white truncate">
                  正式建档入驻客户资产 CRM
                </span>
              </div>
              <button
                type="button"
                onClick={() => setEnrollModalOpen(false)}
                className="p-1 rounded-lg text-[#64748B] hover:bg-[#E2E8F0]/60 dark:hover:bg-[#1E293B]"
              >
                <X className="w-4 h-4" />
              </button>
            </div>

            <div className="p-5 space-y-4 text-xs">
              <p className="text-[#64748B] dark:text-[#94A3B8] leading-relaxed">
                建档后该访客将正式进入「客户资产 CRM」管理库并开启跟进阶段管理；现有主私号消息记录将完整保留。
              </p>

              <div className="space-y-1.5">
                <label className="block font-semibold text-[#0F172A] dark:text-white">
                  客户档案名称
                </label>
                <input
                  type="text"
                  autoFocus
                  value={enrollNameDraft}
                  onChange={(e) => setEnrollNameDraft(e.target.value)}
                  placeholder="请输入买家姓名或公司备注名"
                  className="ui-input !h-9 !text-xs w-full"
                />
              </div>

              <div className="space-y-1.5">
                <label className="block font-semibold text-[#0F172A] dark:text-white">
                  初始跟进阶段
                </label>
                <SelectField
                  value={enrollStageDraft}
                  onChange={(e) => setEnrollStageDraft(e.target.value)}
                >
                  {stageDict.map((st) => (
                    <option key={st.key} value={st.key}>
                      {st.label}
                    </option>
                  ))}
                </SelectField>
              </div>
            </div>

            <div className="px-5 py-3.5 border-t border-[#E2E8F0] dark:border-[#222B3C] bg-[#F8FAFC] dark:bg-[#0D121D] flex items-center justify-end gap-2">
              <button
                type="button"
                onClick={() => setEnrollModalOpen(false)}
                className="ui-btn-secondary !h-8.5 !px-3.5 !text-xs"
              >
                取消
              </button>
              <button
                type="submit"
                disabled={enrollingCrm}
                className="ui-btn-primary !h-8.5 !px-4 !text-xs"
              >
                <Check className="w-3.5 h-3.5" />
                <span>{enrollingCrm ? '建档中...' : '确认建档入库'}</span>
              </button>
            </div>
          </form>
        </div>
      )}

      {/* 全屏高清图片灯箱 Lightbox */}
      {lightboxUrl && (
        <div
          onClick={() => setLightboxUrl(null)}
          className="fixed inset-0 z-[120] bg-slate-950/80 backdrop-blur-sm flex items-center justify-center p-6"
        >
          <div
            onClick={(e) => e.stopPropagation()}
            className="relative max-w-5xl max-h-[88vh] flex flex-col items-center gap-3"
          >
            <img
              src={lightboxUrl}
              alt="高清预览"
              className="max-h-[80vh] max-w-full rounded-xl shadow-2xl border border-white/15 object-contain bg-black/40"
            />
            <div className="flex items-center gap-2.5">
              <a
                href={lightboxUrl}
                download
                target="_blank"
                rel="noreferrer"
                className="h-8 px-3.5 rounded-lg bg-white/15 hover:bg-white/25 text-white text-xs font-medium inline-flex items-center gap-1.5 backdrop-blur-md transition-colors"
              >
                <Download className="w-3.5 h-3.5" />
                <span>下载原图</span>
              </a>
              <button
                type="button"
                onClick={() => setLightboxUrl(null)}
                className="h-8 px-3.5 rounded-lg bg-white/15 hover:bg-white/25 text-white text-xs font-medium inline-flex items-center gap-1.5 backdrop-blur-md transition-colors"
              >
                <X className="w-3.5 h-3.5" />
                <span>关闭预览 (Esc)</span>
              </button>
            </div>
          </div>
        </div>
      )}

      {/* 陌生人 / 跨号首触达防封二次确认弹窗 */}
      <Modal
        open={!!pendingColdSend}
        onClose={() => setPendingColdSend(null)}
        title="⚠️ 陌生会话首次主动触达（防封预警）"
        subtitle="当前扫码通道与该客户尚无任何历史互动记录"
        maxWidth="max-w-md"
      >
        {pendingColdSend && (
          <div className="space-y-4">
            <div className="p-3.5 rounded-xl bg-amber-50 dark:bg-amber-950/35 border border-amber-200 dark:border-amber-800/70 space-y-2 text-xs text-amber-900 dark:text-amber-200 leading-relaxed">
              <div className="flex items-start gap-2 font-semibold">
                <ShieldAlert className="w-4 h-4 text-amber-600 dark:text-amber-400 shrink-0 mt-0.5" />
                <span>
                  通道「{pendingColdSend.channelName}」
                  {pendingColdSend.channelPhone ? `（${pendingColdSend.channelPhone}）` : ''}
                  与客户「{pendingColdSend.contactName}」
                  {pendingColdSend.contactPhone ? `（${pendingColdSend.contactPhone}）` : ''}
                  从未有过聊天记录。
                </span>
              </div>
              <p>
                向未曾互发过消息、且未保存通讯录的陌生号码发起首条主动私信（Cold DM），是触发 WhatsApp 实时封号风控（尤其是新号、虚拟段号、跨国号码）的首要原因。
              </p>
              {messages.some(
                (m) => m.channel_id !== pendingColdSend.channelId && m.ack_status !== 'blocked'
              ) && (
                <p className="font-medium text-amber-800 dark:text-amber-100">
                  💡 检测到该客户已在其他通道有历史会话，强烈建议取消本次发送并切回原互动通道回复。
                </p>
              )}
            </div>

            <div className="p-3 rounded-xl bg-[#F8FAFC] dark:bg-[#0D121D] border border-[#E2E8F0] dark:border-[#222B3C] text-xs space-y-1">
              <div className="text-[#64748B] dark:text-[#94A3B8]">待发送内容预览：</div>
              <div className="text-[#0F172A] dark:text-white break-words line-clamp-3 font-medium">
                {pendingColdSend.fileName
                  ? `[附件: ${pendingColdSend.fileName}] ${pendingColdSend.contentToSend}`
                  : pendingColdSend.contentToSend}
              </div>
              <div className="text-[11px] text-[#64748B] dark:text-[#94A3B8] pt-1">
                确认后后台将自动执行号码注册预检（IsOnWhatsApp）并模拟 2.0~4.0 秒拟人输入状态后发出。
              </div>
            </div>

            <div className="flex items-center justify-end gap-2.5 pt-1">
              <button
                type="button"
                onClick={() => setPendingColdSend(null)}
                className="ui-btn-secondary !h-9 !px-3.5 !text-xs"
              >
                取消并保留草稿
              </button>
              <button
                type="button"
                onClick={() => {
                  const snap = pendingColdSend;
                  setPendingColdSend(null);
                  if (
                    selectedIdRef.current !== snap.contactId ||
                    activeContactRef.current?.id !== snap.contactId
                  ) {
                    toast.info('当前会话已切换，已取消原会话的冷启动发送');
                    return;
                  }
                  confirmedColdPairsRef.current.add(`${snap.contactId}:${snap.channelId}`);
                  commitEnqueueOutboundSend(snap);
                }}
                className="h-9 px-4 rounded-xl text-xs font-semibold bg-amber-600 hover:bg-amber-700 text-white shadow-sm transition-colors inline-flex items-center gap-1.5"
              >
                <Send className="w-3.5 h-3.5" />
                <span>已知晓风险，继续发送</span>
              </button>
            </div>
          </div>
        )}
      </Modal>
    </div>
  );
};
