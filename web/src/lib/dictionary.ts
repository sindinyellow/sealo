export type DictColor =
  | 'blue'
  | 'indigo'
  | 'cyan'
  | 'emerald'
  | 'amber'
  | 'rose'
  | 'violet'
  | 'slate';

export type StageCategory = 'active' | 'won' | 'lost';

export interface StageDictItem {
  key: string;
  label: string;
  color: DictColor;
  category: StageCategory;
  sort_order: number;
  is_default: boolean;
}

export interface TagDictItem {
  label: string;
  color: DictColor;
  sort_order: number;
}

export interface ColorStyleMeta {
  value: DictColor;
  name: string;
  dotClass: string;
  swatchClass: string;
  pillClass: string;
  barClass: string;
}

export const DICT_COLOR_OPTIONS: ColorStyleMeta[] = [
  {
    value: 'blue',
    name: '海蓝',
    dotClass: 'bg-[#2563EB] dark:bg-[#60A5FA]',
    swatchClass: 'bg-[#2563EB]',
    pillClass:
      'border-[#93C5FD] bg-[#EFF6FF] text-[#1D4ED8] dark:bg-[#1E3A8A]/40 dark:border-[#2563EB]/60 dark:text-[#93C5FD]',
    barClass: 'bg-[#2563EB] dark:bg-[#3B82F6]',
  },
  {
    value: 'indigo',
    name: '靛青',
    dotClass: 'bg-indigo-500 dark:bg-indigo-400',
    swatchClass: 'bg-indigo-500',
    pillClass:
      'border-indigo-300 bg-indigo-50 text-indigo-700 dark:bg-indigo-950/50 dark:border-indigo-700/70 dark:text-indigo-300',
    barClass: 'bg-indigo-500 dark:bg-indigo-400',
  },
  {
    value: 'cyan',
    name: '晴空',
    dotClass: 'bg-cyan-500 dark:bg-cyan-400',
    swatchClass: 'bg-cyan-500',
    pillClass:
      'border-cyan-300 bg-cyan-50 text-cyan-700 dark:bg-cyan-950/50 dark:border-cyan-700/70 dark:text-cyan-300',
    barClass: 'bg-cyan-500 dark:bg-cyan-400',
  },
  {
    value: 'emerald',
    name: '翠绿',
    dotClass: 'bg-emerald-500 dark:bg-emerald-400',
    swatchClass: 'bg-emerald-500',
    pillClass:
      'border-emerald-300 bg-emerald-50 text-emerald-700 dark:bg-emerald-950/50 dark:border-emerald-700/70 dark:text-emerald-300',
    barClass: 'bg-emerald-500 dark:bg-emerald-400',
  },
  {
    value: 'amber',
    name: '琥珀',
    dotClass: 'bg-amber-500 dark:bg-amber-400',
    swatchClass: 'bg-amber-500',
    pillClass:
      'border-amber-300 bg-amber-50 text-amber-700 dark:bg-amber-950/50 dark:border-amber-700/70 dark:text-amber-300',
    barClass: 'bg-amber-500 dark:bg-amber-400',
  },
  {
    value: 'rose',
    name: '珊瑚',
    dotClass: 'bg-rose-500 dark:bg-rose-400',
    swatchClass: 'bg-rose-500',
    pillClass:
      'border-rose-300 bg-rose-50 text-rose-700 dark:bg-rose-950/50 dark:border-rose-700/70 dark:text-rose-300',
    barClass: 'bg-rose-500 dark:bg-rose-400',
  },
  {
    value: 'violet',
    name: '紫罗兰',
    dotClass: 'bg-violet-500 dark:bg-violet-400',
    swatchClass: 'bg-violet-500',
    pillClass:
      'border-violet-300 bg-violet-50 text-violet-700 dark:bg-violet-950/50 dark:border-violet-700/70 dark:text-violet-300',
    barClass: 'bg-violet-500 dark:bg-violet-400',
  },
  {
    value: 'slate',
    name: '岩灰',
    dotClass: 'bg-slate-400 dark:bg-slate-400',
    swatchClass: 'bg-slate-500',
    pillClass:
      'border-slate-300 bg-slate-100 text-slate-700 dark:bg-slate-800/80 dark:border-slate-600 dark:text-slate-300',
    barClass: 'bg-slate-400 dark:bg-slate-500',
  },
];

export const DICT_COLOR_MAP: Record<DictColor, ColorStyleMeta> = DICT_COLOR_OPTIONS.reduce(
  (acc, item) => {
    acc[item.value] = item;
    return acc;
  },
  {} as Record<DictColor, ColorStyleMeta>
);

export function getColorMeta(color?: string): ColorStyleMeta {
  if (color && color in DICT_COLOR_MAP) {
    return DICT_COLOR_MAP[color as DictColor];
  }
  return DICT_COLOR_MAP.blue;
}

export const STAGE_CATEGORY_META: Record<
  StageCategory,
  { label: string; shortLabel: string; hint: string }
> = {
  active: {
    label: '跟进推进中',
    shortLabel: '推进中',
    hint: '计入在途活跃询盘池',
  },
  won: {
    label: '赢单已成交',
    shortLabel: '成交',
    hint: '计入经营看板成交率与龙虎榜业绩',
  },
  lost: {
    label: '暂缓 / 待培育',
    shortLabel: '待培育',
    hint: '自动归入收件箱「待培育池」沉淀孵化',
  },
};

export const DEFAULT_STAGE_DICTIONARY: StageDictItem[] = [
  {
    key: 'following',
    label: '新询盘沟通',
    color: 'blue',
    category: 'active',
    sort_order: 1,
    is_default: true,
  },
  {
    key: 'quoted',
    label: '已报价 / 发PI',
    color: 'indigo',
    category: 'active',
    sort_order: 2,
    is_default: false,
  },
  {
    key: 'sampling',
    label: '寄样测试中',
    color: 'amber',
    category: 'active',
    sort_order: 3,
    is_default: false,
  },
  {
    key: 'negotiating',
    label: '高意向逼单',
    color: 'violet',
    category: 'active',
    sort_order: 4,
    is_default: false,
  },
  {
    key: 'won',
    label: '已成交锁单',
    color: 'emerald',
    category: 'won',
    sort_order: 5,
    is_default: false,
  },
  {
    key: 'lost',
    label: '暂缓 / 待培育',
    color: 'slate',
    category: 'lost',
    sort_order: 6,
    is_default: false,
  },
];

export const DEFAULT_TAG_DICTIONARY: TagDictItem[] = [
  { label: '重点客户', color: 'rose', sort_order: 1 },
  { label: '高意向', color: 'amber', sort_order: 2 },
  { label: '老客复购', color: 'emerald', sort_order: 3 },
  { label: '大额采购', color: 'violet', sort_order: 4 },
  { label: '定制需求', color: 'blue', sort_order: 5 },
  { label: '代理分销', color: 'cyan', sort_order: 6 },
  { label: '价格敏感', color: 'indigo', sort_order: 7 },
  { label: '待回访', color: 'slate', sort_order: 8 },
];

export function resolveStageMeta(stageKey: string, stages: StageDictItem[]): StageDictItem {
  const list = stages.length > 0 ? stages : DEFAULT_STAGE_DICTIONARY;
  const found = list.find((s) => s.key === stageKey);
  if (found) return found;
  return list.find((s) => s.is_default) || list[0];
}

const HASH_FALLBACK_COLORS: DictColor[] = [
  'blue',
  'indigo',
  'emerald',
  'amber',
  'violet',
  'cyan',
  'rose',
];

export function resolveTagPillClass(tagLabel: string, tagDict: TagDictItem[]): string {
  const matched = tagDict.find((item) => item.label === tagLabel);
  if (matched) {
    return getColorMeta(matched.color).pillClass;
  }
  let h = 0;
  for (let i = 0; i < tagLabel.length; i++) {
    h = (h << 5) - h + tagLabel.charCodeAt(i);
    h |= 0;
  }
  const fallbackColor = HASH_FALLBACK_COLORS[Math.abs(h) % HASH_FALLBACK_COLORS.length];
  return getColorMeta(fallbackColor).pillClass;
}

export const OUTBOUND_LANG_RAW = '__RAW__';

export interface LangDictItem {
  code: string;
  label: string;
  is_default: boolean;
  sort_order: number;
}

export const DEFAULT_LANG_DICTIONARY: LangDictItem[] = [
  { code: 'English', label: '英语', is_default: true, sort_order: 1 },
  { code: 'Portuguese', label: '葡语', is_default: false, sort_order: 2 },
  { code: 'Spanish', label: '西语', is_default: false, sort_order: 3 },
  { code: 'Arabic', label: '阿语', is_default: false, sort_order: 4 },
  { code: 'French', label: '法语', is_default: false, sort_order: 5 },
  { code: 'German', label: '德语', is_default: false, sort_order: 6 },
  { code: 'Russian', label: '俄语', is_default: false, sort_order: 7 },
  { code: 'Japanese', label: '日语', is_default: false, sort_order: 8 },
  { code: 'Korean', label: '韩语', is_default: false, sort_order: 9 },
  { code: 'Italian', label: '意语', is_default: false, sort_order: 10 },
  { code: 'Vietnamese', label: '越语', is_default: false, sort_order: 11 },
  { code: 'Thai', label: '泰语', is_default: false, sort_order: 12 },
  { code: 'Indonesian', label: '印尼语', is_default: false, sort_order: 13 },
  { code: 'Turkish', label: '土耳其语', is_default: false, sort_order: 14 },
];

export function resolveOutboundLangLabel(code: string, langDict: LangDictItem[]): string {
  const trimmed = (code || '').trim();
  if (!trimmed || trimmed === OUTBOUND_LANG_RAW) {
    return '原文发送';
  }
  const matched = langDict.find((it) => it.code.toLowerCase() === trimmed.toLowerCase());
  if (matched) {
    return matched.label;
  }
  return trimmed;
}
