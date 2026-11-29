import React, { useEffect, useMemo, useState } from 'react';
import {
  Layers,
  Tag,
  Languages,
  Plus,
  Trash2,
  ArrowUp,
  ArrowDown,
  RotateCcw,
  Check,
  Save,
  ArrowRight,
  Search,
  X,
} from 'lucide-react';
import { apiFetch } from '../lib/api';
import {
  DEFAULT_LANG_DICTIONARY,
  DEFAULT_STAGE_DICTIONARY,
  DEFAULT_TAG_DICTIONARY,
  DICT_COLOR_OPTIONS,
  DictColor,
  getColorMeta,
  LangDictItem,
  StageCategory,
  StageDictItem,
  TagDictItem,
} from '../lib/dictionary';
import { useAppStore } from '../stores/appStore';
import { Badge, SelectField } from './ui/Primitives';
import { toast } from './ui/Toast';

type DictSectionKey = 'stages' | 'tags' | 'languages';

interface DictNavItem {
  key: DictSectionKey;
  title: string;
  subtitle: string;
  count: number;
  dirty: boolean;
  keywords: string;
  icon: React.ReactNode;
  iconBgClass: string;
}

interface DictNavGroup {
  groupTitle: string;
  items: DictNavItem[];
}

export const DictionarySettingsPanel: React.FC = () => {
  const { stageDict, tagDict, langDict, setStageDict, setTagDict, setLangDict, setActiveTab } =
    useAppStore();

  const [activeDict, setActiveDict] = useState<DictSectionKey>('stages');
  const [navSearch, setNavSearch] = useState('');
  const [stagesDraft, setStagesDraft] = useState<StageDictItem[]>([]);
  const [tagsDraft, setTagsDraft] = useState<TagDictItem[]>([]);
  const [langsDraft, setLangsDraft] = useState<LangDictItem[]>([]);
  const [savingStages, setSavingStages] = useState(false);
  const [savingTags, setSavingTags] = useState(false);
  const [savingLangs, setSavingLangs] = useState(false);

  useEffect(() => {
    setStagesDraft(stageDict.map((s) => ({ ...s })));
  }, [stageDict]);

  useEffect(() => {
    setTagsDraft(tagDict.map((t) => ({ ...t })));
  }, [tagDict]);

  useEffect(() => {
    setLangsDraft(langDict.map((l) => ({ ...l })));
  }, [langDict]);

  // --- Stage Dictionary Actions ---
  const moveStage = (idx: number, dir: -1 | 1) => {
    const target = idx + dir;
    if (target < 0 || target >= stagesDraft.length) return;
    const next = [...stagesDraft];
    const [removed] = next.splice(idx, 1);
    next.splice(target, 0, removed);
    setStagesDraft(next.map((item, i) => ({ ...item, sort_order: i + 1 })));
  };

  const updateStageField = <K extends keyof StageDictItem>(
    idx: number,
    field: K,
    value: StageDictItem[K]
  ) => {
    setStagesDraft((prev) =>
      prev.map((item, i) => {
        if (field === 'is_default' && value === true) {
          return { ...item, is_default: i === idx };
        }
        return i === idx ? { ...item, [field]: value } : item;
      })
    );
  };

  const addStageRow = () => {
    if (stagesDraft.length >= 16) {
      toast.error('最多支持配置 16 个跟进阶段');
      return;
    }
    const paletteCycle: DictColor[] = [
      'cyan',
      'indigo',
      'amber',
      'violet',
      'emerald',
      'rose',
      'blue',
    ];
    const nextColor = paletteCycle[stagesDraft.length % paletteCycle.length];
    setStagesDraft((prev) => [
      ...prev,
      {
        key: '',
        label: '',
        color: nextColor,
        category: 'active',
        sort_order: prev.length + 1,
        is_default: prev.length === 0,
      },
    ]);
  };

  const removeStageRow = (idx: number) => {
    if (stagesDraft.length <= 1) {
      toast.error('至少需要保留 1 个跟进阶段');
      return;
    }
    const wasDefault = stagesDraft[idx].is_default;
    const next = stagesDraft
      .filter((_, i) => i !== idx)
      .map((item, i) => ({ ...item, sort_order: i + 1 }));
    if (wasDefault && next.length > 0) {
      next[0].is_default = true;
    }
    setStagesDraft(next);
  };

  const handleSaveStages = async () => {
    for (let i = 0; i < stagesDraft.length; i++) {
      if (!stagesDraft[i].label.trim()) {
        toast.error(`请填写第 ${i + 1} 个跟进阶段的名称`);
        return;
      }
    }
    setSavingStages(true);
    try {
      const res = await apiFetch<{
        stages: StageDictItem[];
        migrated_count: number;
      }>('/api/v1/dictionaries/stages', {
        method: 'PUT',
        body: JSON.stringify({ stages: stagesDraft }),
      });
      setStageDict(res.stages);
      if (res.migrated_count > 0) {
        toast.success(`跟进阶段字典已保存（已自动迁移 ${res.migrated_count} 位原阶段客户至默认节点）`);
      } else {
        toast.success('跟进阶段字典已保存并对全团队即时生效');
      }
    } catch (err: any) {
      toast.error(err.message || '保存跟进阶段字典失败');
    } finally {
      setSavingStages(false);
    }
  };

  // --- Tag Dictionary Actions ---
  const moveTag = (idx: number, dir: -1 | 1) => {
    const target = idx + dir;
    if (target < 0 || target >= tagsDraft.length) return;
    const next = [...tagsDraft];
    const [removed] = next.splice(idx, 1);
    next.splice(target, 0, removed);
    setTagsDraft(next.map((item, i) => ({ ...item, sort_order: i + 1 })));
  };

  const updateTagField = <K extends keyof TagDictItem>(
    idx: number,
    field: K,
    value: TagDictItem[K]
  ) => {
    setTagsDraft((prev) =>
      prev.map((item, i) => (i === idx ? { ...item, [field]: value } : item))
    );
  };

  const addTagRow = () => {
    if (tagsDraft.length >= 24) {
      toast.error('最多支持配置 24 个客户业务标签');
      return;
    }
    const paletteCycle: DictColor[] = [
      'rose',
      'amber',
      'emerald',
      'violet',
      'blue',
      'cyan',
      'indigo',
    ];
    const nextColor = paletteCycle[tagsDraft.length % paletteCycle.length];
    setTagsDraft((prev) => [
      ...prev,
      {
        label: '',
        color: nextColor,
        sort_order: prev.length + 1,
      },
    ]);
  };

  const removeTagRow = (idx: number) => {
    setTagsDraft((prev) =>
      prev.filter((_, i) => i !== idx).map((item, i) => ({ ...item, sort_order: i + 1 }))
    );
  };

  const handleSaveTags = async () => {
    const nonEmpty = tagsDraft.filter((t) => t.label.trim() !== '');
    setSavingTags(true);
    try {
      const res = await apiFetch<{ tags: TagDictItem[] }>('/api/v1/dictionaries/tags', {
        method: 'PUT',
        body: JSON.stringify({ tags: nonEmpty }),
      });
      setTagDict(res.tags);
      toast.success('客户业务标签字典已保存并对全团队即时生效');
    } catch (err: any) {
      toast.error(err.message || '保存客户业务标签字典失败');
    } finally {
      setSavingTags(false);
    }
  };

  // --- Language Dictionary Actions ---
  const moveLang = (idx: number, dir: -1 | 1) => {
    const target = idx + dir;
    if (target < 0 || target >= langsDraft.length) return;
    const next = [...langsDraft];
    const [removed] = next.splice(idx, 1);
    next.splice(target, 0, removed);
    setLangsDraft(next.map((item, i) => ({ ...item, sort_order: i + 1 })));
  };

  const updateLangField = <K extends keyof LangDictItem>(
    idx: number,
    field: K,
    value: LangDictItem[K]
  ) => {
    setLangsDraft((prev) =>
      prev.map((item, i) => {
        if (field === 'is_default' && value === true) {
          return { ...item, is_default: i === idx };
        }
        return i === idx ? { ...item, [field]: value } : item;
      })
    );
  };

  const addLangRow = () => {
    if (langsDraft.length >= 32) {
      toast.error('最多支持配置 32 种常用翻译语言');
      return;
    }
    setLangsDraft((prev) => [
      ...prev,
      {
        code: '',
        label: '',
        is_default: prev.length === 0,
        sort_order: prev.length + 1,
      },
    ]);
  };

  const removeLangRow = (idx: number) => {
    if (langsDraft.length <= 1) {
      toast.error('请至少保留一种常用翻译语言');
      return;
    }
    setLangsDraft((prev) => {
      const next = prev
        .filter((_, i) => i !== idx)
        .map((item, i) => ({ ...item, sort_order: i + 1 }));
      if (next.length > 0 && !next.some((item) => item.is_default)) {
        next[0] = { ...next[0], is_default: true };
      }
      return next;
    });
  };

  const handleSaveLangs = async () => {
    const cleaned = langsDraft
      .map((l, idx) => ({
        ...l,
        label: l.label.trim() || l.code.trim(),
        code: l.code.trim() || l.label.trim(),
        sort_order: idx + 1,
      }))
      .filter((l) => l.code !== '');
    if (cleaned.length === 0) {
      toast.error('请至少配置一种有效的常用翻译语言');
      return;
    }
    if (!cleaned.some((l) => l.is_default)) {
      cleaned[0].is_default = true;
    }
    setSavingLangs(true);
    try {
      const res = await apiFetch<{ languages: LangDictItem[] }>(
        '/api/v1/dictionaries/languages',
        {
          method: 'PUT',
          body: JSON.stringify({ languages: cleaned }),
        }
      );
      setLangDict(res.languages);
      toast.success('常用翻译语言字典已保存并对全团队即时生效');
    } catch (err: any) {
      toast.error(err.message || '保存常用翻译语言字典失败');
    } finally {
      setSavingLangs(false);
    }
  };

  const stagesDirty = useMemo(
    () =>
      stagesDraft.length > 0 &&
      JSON.stringify(stagesDraft) !== JSON.stringify(stageDict),
    [stagesDraft, stageDict]
  );

  const tagsDirty = useMemo(
    () => JSON.stringify(tagsDraft) !== JSON.stringify(tagDict),
    [tagsDraft, tagDict]
  );

  const langsDirty = useMemo(
    () =>
      langsDraft.length > 0 &&
      JSON.stringify(langsDraft) !== JSON.stringify(langDict),
    [langsDraft, langDict]
  );

  const dirtyCount = (stagesDirty ? 1 : 0) + (tagsDirty ? 1 : 0) + (langsDirty ? 1 : 0);

  const dictGroups: DictNavGroup[] = useMemo(
    () => [
      {
        groupTitle: '客户与销售转化',
        items: [
          {
            key: 'stages',
            title: '客户跟进阶段',
            subtitle: '跟进漏斗与赢单归类',
            count: stagesDraft.length,
            dirty: stagesDirty,
            keywords: '阶段 漏斗 转化 跟进 stage',
            icon: <Layers className="w-4 h-4" />,
            iconBgClass:
              'bg-[#EFF6FF] dark:bg-[#1E3A8A]/40 text-[#2563EB] dark:text-[#60A5FA]',
          },
          {
            key: 'tags',
            title: '客户业务标签',
            subtitle: '画像分类与快捷贴标',
            count: tagsDraft.length,
            dirty: tagsDirty,
            keywords: '标签 画像 贴标 分类 tag',
            icon: <Tag className="w-4 h-4" />,
            iconBgClass:
              'bg-emerald-50 dark:bg-emerald-950/50 text-emerald-600 dark:text-emerald-400',
          },
        ],
      },
      {
        groupTitle: '收件箱与沟通效率',
        items: [
          {
            key: 'languages',
            title: '常用翻译语言',
            subtitle: '发信译文语种与默认兜底',
            count: langsDraft.length,
            dirty: langsDirty,
            keywords: '语言 翻译 语种 外语 原文 language',
            icon: <Languages className="w-4 h-4" />,
            iconBgClass:
              'bg-sky-50 dark:bg-sky-950/50 text-sky-600 dark:text-sky-400',
          },
        ],
      },
    ],
    [stagesDraft.length, stagesDirty, tagsDraft.length, tagsDirty, langsDraft.length, langsDirty]
  );

  const filteredDictGroups = useMemo(() => {
    const q = navSearch.trim().toLowerCase();
    if (!q) return dictGroups;
    return dictGroups
      .map((grp) => ({
        ...grp,
        items: grp.items.filter(
          (item) =>
            item.title.toLowerCase().includes(q) ||
            item.subtitle.toLowerCase().includes(q) ||
            item.keywords.toLowerCase().includes(q) ||
            grp.groupTitle.toLowerCase().includes(q)
        ),
      }))
      .filter((grp) => grp.items.length > 0);
  }, [dictGroups, navSearch]);

  return (
    <div className="flex-1 flex flex-col h-full overflow-hidden bg-[#F8FAFC] dark:bg-[#0D121D]">
      {/* 顶栏 */}
      <div className="h-[60px] px-7 border-b border-[#E2E8F0] dark:border-[#222B3C] bg-white dark:bg-[#121826] flex items-center justify-between gap-4 shrink-0">
        <div className="flex items-center gap-3 min-w-0">
          <h1 className="text-[16px] font-semibold text-[#0F172A] dark:text-white truncate">
            业务字典配置
          </h1>
          <Badge variant="blue" className="hidden sm:inline-flex">
            全团队实时同步
          </Badge>
        </div>

        <button
          type="button"
          onClick={() => setActiveTab('inbox')}
          className="ui-btn-secondary h-8.5 px-3.5 text-xs shrink-0"
        >
          <span>返回统一收件箱</span>
          <ArrowRight className="w-3.5 h-3.5" />
        </button>
      </div>

      {/* 主体：左侧二级字典目录 + 右侧单字典聚焦工作区 */}
      <div className="flex-1 flex flex-col md:flex-row overflow-hidden">
        {/* 左侧二级分类导航栏 */}
        <aside className="w-full md:w-[256px] shrink-0 border-b md:border-b-0 md:border-r border-[#E2E8F0] dark:border-[#222B3C] bg-white dark:bg-[#121826] flex flex-col overflow-hidden">
          <div className="p-3 border-b border-[#F1F5F9] dark:border-[#1E293B]">
            <div className="relative">
              <Search className="w-3.5 h-3.5 text-[#94A3B8] absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none" />
              <input
                type="text"
                value={navSearch}
                onChange={(e) => setNavSearch(e.target.value)}
                placeholder="搜索字典名称或用途..."
                className="w-full h-8 pl-8 pr-7 rounded-lg text-xs bg-[#F8FAFC] dark:bg-[#0D121D] border border-[#E2E8F0] dark:border-[#243047] text-[#0F172A] dark:text-white placeholder:text-[#94A3B8] focus:outline-none focus:border-[#2563EB]"
              />
              {navSearch && (
                <button
                  type="button"
                  onClick={() => setNavSearch('')}
                  title="清空搜索"
                  className="absolute right-2 top-1/2 -translate-y-1/2 text-[#94A3B8] hover:text-[#0F172A] dark:hover:text-white"
                >
                  <X className="w-3.5 h-3.5" />
                </button>
              )}
            </div>
          </div>

          <nav className="flex-1 overflow-y-auto px-3 py-3 space-y-4">
            {filteredDictGroups.map((group) => (
              <div key={group.groupTitle} className="space-y-1.5">
                <div className="px-2 text-[11px] font-semibold tracking-wide text-[#94A3B8] dark:text-[#64748B]">
                  {group.groupTitle}
                </div>
                <div className="space-y-1">
                  {group.items.map((item) => {
                    const isActive = activeDict === item.key;
                    return (
                      <button
                        key={item.key}
                        type="button"
                        onClick={() => setActiveDict(item.key)}
                        className={`w-full text-left px-2.5 py-2.5 rounded-xl border transition-all flex items-center gap-2.5 ${
                          isActive
                            ? 'bg-[#EFF6FF] dark:bg-[#1E3A8A]/35 border-[#BFDBFE] dark:border-[#2563EB]/50 shadow-[0_1px_2px_rgba(37,99,235,0.06)]'
                            : 'bg-transparent border-transparent hover:bg-[#F8FAFC] dark:hover:bg-[#161F30]'
                        }`}
                      >
                        <div
                          className={`w-8 h-8 rounded-lg flex items-center justify-center shrink-0 ${item.iconBgClass}`}
                        >
                          {item.icon}
                        </div>
                        <div className="min-w-0 flex-1">
                          <div className="flex items-center justify-between gap-1.5">
                            <span
                              className={`text-[13px] truncate ${
                                isActive
                                  ? 'font-semibold text-[#1D4ED8] dark:text-[#93C5FD]'
                                  : 'font-medium text-[#0F172A] dark:text-[#E2E8F0]'
                              }`}
                            >
                              {item.title}
                            </span>
                            <div className="flex items-center gap-1.5 shrink-0">
                              {item.dirty && (
                                <span
                                  title="当前有未保存修改"
                                  className="w-2 h-2 rounded-full bg-amber-500 ring-2 ring-amber-200/70 dark:ring-amber-900/60"
                                />
                              )}
                              <span
                                className={`px-1.5 py-0.2 rounded-md text-[10.5px] font-mono ${
                                  isActive
                                    ? 'bg-white/90 dark:bg-[#0D121D] text-[#1D4ED8] dark:text-[#93C5FD] font-semibold'
                                    : 'bg-[#F1F5F9] dark:bg-[#1E293B] text-[#64748B] dark:text-[#94A3B8]'
                                }`}
                              >
                                {item.count}
                              </span>
                            </div>
                          </div>
                          <div className="text-[11px] text-[#64748B] dark:text-[#94A3B8] truncate mt-0.5">
                            {item.subtitle}
                          </div>
                        </div>
                      </button>
                    );
                  })}
                </div>
              </div>
            ))}

            {filteredDictGroups.length === 0 && (
              <div className="py-8 px-3 text-center space-y-2">
                <div className="text-xs text-[#94A3B8]">
                  未找到匹配「{navSearch.trim()}」的字典
                </div>
                <button
                  type="button"
                  onClick={() => setNavSearch('')}
                  className="text-xs font-medium text-[#2563EB] hover:underline"
                >
                  清空搜索词
                </button>
              </div>
            )}
          </nav>

          <div className="px-4 py-2.5 border-t border-[#F1F5F9] dark:border-[#1E293B] text-[11px] shrink-0">
            {dirtyCount > 0 ? (
              <span className="text-amber-600 dark:text-amber-400 font-medium inline-flex items-center gap-1.5">
                <span className="w-1.5 h-1.5 rounded-full bg-amber-500 shrink-0" />
                <span>当前有 {dirtyCount} 个字典存在未保存修改</span>
              </span>
            ) : (
              <span className="text-[#94A3B8]">共 3 类业务字典 · 支持横向扩展</span>
            )}
          </div>
        </aside>

        {/* 右侧单字典聚焦配置区 */}
        <main className="flex-1 overflow-y-auto px-6 py-6">
          <div className="max-w-4xl mx-auto">
            {activeDict === 'stages' && (
              <div className="ui-card overflow-hidden">
                <div className="px-6 py-4 border-b border-[#E2E8F0] dark:border-[#222B3C] flex items-start justify-between flex-wrap gap-4">
                  <div className="flex items-start gap-3">
                    <div className="w-9 h-9 rounded-xl bg-[#EFF6FF] dark:bg-[#1E3A8A]/40 text-[#2563EB] dark:text-[#60A5FA] flex items-center justify-center shrink-0">
                      <Layers className="w-4 h-4" />
                    </div>
                    <div>
                      <div className="flex items-center gap-2 flex-wrap">
                        <h2 className="text-[14.5px] font-semibold text-[#0F172A] dark:text-white">
                          客户跟进阶段漏斗字典
                        </h2>
                        <Badge variant="neutral">{stagesDraft.length} 个阶段</Badge>
                        {stagesDirty && (
                          <Badge variant="amber" dot>
                            未保存修改
                          </Badge>
                        )}
                      </div>
                  <p className="text-xs text-[#64748B] dark:text-[#94A3B8] mt-0.5 leading-relaxed">
                    自定义收件箱顶栏与左栏筛选器的跟进阶段。绑定「看板漏斗归类」后，经营看板转化率与坐席业绩榜自动精准统计；删除阶段时存量客户将平滑归入默认阶段。
                  </p>
                </div>
              </div>

              <div className="flex items-center gap-2 shrink-0">
                <button
                  type="button"
                  onClick={() =>
                    setStagesDraft(DEFAULT_STAGE_DICTIONARY.map((s) => ({ ...s })))
                  }
                  className="h-8.5 px-3 rounded-lg text-xs font-medium text-[#64748B] hover:text-[#0F172A] dark:hover:text-white inline-flex items-center gap-1.5 transition-colors"
                >
                  <RotateCcw className="w-3.5 h-3.5" />
                  <span>恢复标准模板</span>
                </button>
                <button
                  type="button"
                  onClick={addStageRow}
                  className="ui-btn-secondary h-8.5 px-3 text-xs"
                >
                  <Plus className="w-3.5 h-3.5" />
                  <span>新增阶段</span>
                </button>
                <button
                  type="button"
                  disabled={savingStages}
                  onClick={handleSaveStages}
                  className="ui-btn-primary h-8.5 px-4 text-xs"
                >
                  <Save className="w-3.5 h-3.5" />
                  <span>{savingStages ? '保存中...' : '保存阶段字典'}</span>
                </button>
              </div>
            </div>

            <div className="p-6 space-y-2.5">
              <div className="hidden md:grid grid-cols-12 gap-3 px-2.5 pb-1 text-[11px] font-semibold text-[#64748B]">
                <div className="col-span-1">排序</div>
                <div className="col-span-3">阶段名称</div>
                <div className="col-span-3">语义配色</div>
                <div className="col-span-2">看板漏斗归类</div>
                <div className="col-span-1">胶囊预览</div>
                <div className="col-span-2 text-right">默认进线 / 操作</div>
              </div>

              {stagesDraft.map((st, idx) => {
                const cMeta = getColorMeta(st.color);
                return (
                  <div
                    key={st.key || `stage-${idx}`}
                    className="grid grid-cols-1 md:grid-cols-12 gap-3 items-center p-2.5 rounded-xl bg-[#F8FAFC]/80 dark:bg-[#0E1422] border border-[#E2E8F0] dark:border-[#222B3C]"
                  >
                    <div className="md:col-span-1 flex items-center gap-1">
                      <button
                        type="button"
                        disabled={idx === 0}
                        onClick={() => moveStage(idx, -1)}
                        className="p-1 rounded border border-[#E2E8F0] dark:border-[#28354C] bg-white dark:bg-[#151E30] text-[#64748B] hover:text-[#2563EB] disabled:opacity-35 transition-colors"
                        title="上移"
                      >
                        <ArrowUp className="w-3 h-3" />
                      </button>
                      <button
                        type="button"
                        disabled={idx === stagesDraft.length - 1}
                        onClick={() => moveStage(idx, 1)}
                        className="p-1 rounded border border-[#E2E8F0] dark:border-[#28354C] bg-white dark:bg-[#151E30] text-[#64748B] hover:text-[#2563EB] disabled:opacity-35 transition-colors"
                        title="下移"
                      >
                        <ArrowDown className="w-3 h-3" />
                      </button>
                    </div>

                    <div className="md:col-span-3">
                      <input
                        type="text"
                        maxLength={24}
                        value={st.label}
                        onChange={(e) => updateStageField(idx, 'label', e.target.value)}
                        placeholder="输入阶段名称（如：寄样测试中）"
                        className="w-full h-8 px-2.5 text-xs font-medium rounded-lg border border-[#CBD5E1] dark:border-[#2A3548] bg-white dark:bg-[#121826] text-[#0F172A] dark:text-white focus:outline-none focus:border-[#2563EB]"
                      />
                    </div>

                    <div className="md:col-span-3 flex items-center gap-1.5 flex-wrap">
                      {DICT_COLOR_OPTIONS.map((opt) => {
                        const selected = st.color === opt.value;
                        return (
                          <button
                            key={opt.value}
                            type="button"
                            title={opt.name}
                            onClick={() => updateStageField(idx, 'color', opt.value)}
                            className={`w-5 h-5 rounded-full ${opt.swatchClass} flex items-center justify-center transition-transform ${
                              selected
                                ? 'ring-2 ring-offset-2 ring-[#0F172A] dark:ring-white dark:ring-offset-[#0E1422] scale-110'
                                : 'opacity-70 hover:opacity-100'
                            }`}
                          >
                            {selected && <Check className="w-3 h-3 text-white stroke-[2.5]" />}
                          </button>
                        );
                      })}
                    </div>

                    <div className="md:col-span-2">
                      <SelectField
                        compact
                        value={st.category}
                        onChange={(e) =>
                          updateStageField(idx, 'category', e.target.value as StageCategory)
                        }
                      >
                        <option value="active">推进中 (在途)</option>
                        <option value="won">赢单成交</option>
                        <option value="lost">暂缓 / 待培育</option>
                      </SelectField>
                    </div>

                    <div className="md:col-span-1 min-w-0">
                      <span
                        className={`inline-flex items-center gap-1 px-2 py-0.5 rounded-md border text-[11px] font-medium truncate max-w-full ${cMeta.pillClass}`}
                      >
                        <span className={`w-1.5 h-1.5 rounded-full shrink-0 ${cMeta.dotClass}`} />
                        <span className="truncate">{st.label.trim() || '预览'}</span>
                      </span>
                    </div>

                    <div className="md:col-span-2 flex items-center justify-end gap-2">
                      <button
                        type="button"
                        onClick={() => updateStageField(idx, 'is_default', true)}
                        className={`h-7 px-2.5 rounded-lg border text-[11px] font-medium inline-flex items-center gap-1 transition-all ${
                          st.is_default
                            ? 'border-[#93C5FD] bg-[#EFF6FF] text-[#1D4ED8] dark:bg-[#1E3A8A]/45 dark:border-[#2563EB] dark:text-[#93C5FD]'
                            : 'border-[#E2E8F0] dark:border-[#28354C] bg-white dark:bg-[#151E30] text-[#64748B] hover:border-[#93C5FD] hover:text-[#2563EB]'
                        }`}
                      >
                        {st.is_default && <Check className="w-3 h-3" />}
                        <span>{st.is_default ? '新客默认' : '设为默认'}</span>
                      </button>

                      <button
                        type="button"
                        disabled={stagesDraft.length <= 1}
                        onClick={() => removeStageRow(idx)}
                        className="p-1.5 rounded-lg text-[#94A3B8] hover:text-rose-600 hover:bg-rose-50 dark:hover:bg-rose-950/40 disabled:opacity-30 transition-colors"
                        title="删除阶段"
                      >
                        <Trash2 className="w-3.5 h-3.5" />
                      </button>
                    </div>
                  </div>
                );
              })}
            </div>
          </div>
            )}

            {activeDict === 'tags' && (
              <div className="ui-card overflow-hidden">
                <div className="px-6 py-4 border-b border-[#E2E8F0] dark:border-[#222B3C] flex items-start justify-between flex-wrap gap-4">
                  <div className="flex items-start gap-3">
                    <div className="w-9 h-9 rounded-xl bg-emerald-50 dark:bg-emerald-950/50 text-emerald-600 dark:text-emerald-400 flex items-center justify-center shrink-0">
                      <Tag className="w-4 h-4" />
                    </div>
                    <div>
                      <div className="flex items-center gap-2 flex-wrap">
                        <h2 className="text-[14.5px] font-semibold text-[#0F172A] dark:text-white">
                          客户业务标签字典
                        </h2>
                        <Badge variant="neutral">{tagsDraft.length} 个标签</Badge>
                        {tagsDirty && (
                          <Badge variant="amber" dot>
                            未保存修改
                          </Badge>
                        )}
                      </div>
                  <p className="text-xs text-[#64748B] dark:text-[#94A3B8] mt-0.5 leading-relaxed">
                    统一规范企业客户价值与画像标签库（纯字典模式）。全团队坐席可在聊天顶栏「贴标」下拉框与右侧档案栏一键勾选，杜绝命名混乱。
                  </p>
                </div>
              </div>

              <div className="flex items-center gap-2 shrink-0">
                <button
                  type="button"
                  onClick={() => setTagsDraft(DEFAULT_TAG_DICTIONARY.map((t) => ({ ...t })))}
                  className="h-8.5 px-3 rounded-lg text-xs font-medium text-[#64748B] hover:text-[#0F172A] dark:hover:text-white inline-flex items-center gap-1.5 transition-colors"
                >
                  <RotateCcw className="w-3.5 h-3.5" />
                  <span>恢复通用模板</span>
                </button>
                <button
                  type="button"
                  onClick={addTagRow}
                  className="ui-btn-secondary h-8.5 px-3 text-xs"
                >
                  <Plus className="w-3.5 h-3.5" />
                  <span>新增标签</span>
                </button>
                <button
                  type="button"
                  disabled={savingTags}
                  onClick={handleSaveTags}
                  className="ui-btn-primary h-8.5 px-4 text-xs"
                >
                  <Save className="w-3.5 h-3.5" />
                  <span>{savingTags ? '保存中...' : '保存标签字典'}</span>
                </button>
              </div>
            </div>

            <div className="p-6 space-y-2.5">
              <div className="hidden md:grid grid-cols-12 gap-3 px-2.5 pb-1 text-[11px] font-semibold text-[#64748B]">
                <div className="col-span-1">排序</div>
                <div className="col-span-4">业务标签名称</div>
                <div className="col-span-4">语义配色</div>
                <div className="col-span-2">胶囊样式预览</div>
                <div className="col-span-1 text-right">操作</div>
              </div>

              {tagsDraft.map((tg, idx) => {
                const cMeta = getColorMeta(tg.color);
                return (
                  <div
                    key={`tag-row-${idx}`}
                    className="grid grid-cols-1 md:grid-cols-12 gap-3 items-center p-2.5 rounded-xl bg-[#F8FAFC]/80 dark:bg-[#0E1422] border border-[#E2E8F0] dark:border-[#222B3C]"
                  >
                    <div className="md:col-span-1 flex items-center gap-1">
                      <button
                        type="button"
                        disabled={idx === 0}
                        onClick={() => moveTag(idx, -1)}
                        className="p-1 rounded border border-[#E2E8F0] dark:border-[#28354C] bg-white dark:bg-[#151E30] text-[#64748B] hover:text-[#2563EB] disabled:opacity-35 transition-colors"
                        title="上移"
                      >
                        <ArrowUp className="w-3 h-3" />
                      </button>
                      <button
                        type="button"
                        disabled={idx === tagsDraft.length - 1}
                        onClick={() => moveTag(idx, 1)}
                        className="p-1 rounded border border-[#E2E8F0] dark:border-[#28354C] bg-white dark:bg-[#151E30] text-[#64748B] hover:text-[#2563EB] disabled:opacity-35 transition-colors"
                        title="下移"
                      >
                        <ArrowDown className="w-3 h-3" />
                      </button>
                    </div>

                    <div className="md:col-span-4">
                      <input
                        type="text"
                        maxLength={28}
                        value={tg.label}
                        onChange={(e) => updateTagField(idx, 'label', e.target.value)}
                        placeholder="输入业务标签名称（如：重点客户）"
                        className="w-full h-8 px-2.5 text-xs font-medium rounded-lg border border-[#CBD5E1] dark:border-[#2A3548] bg-white dark:bg-[#121826] text-[#0F172A] dark:text-white focus:outline-none focus:border-[#2563EB]"
                      />
                    </div>

                    <div className="md:col-span-4 flex items-center gap-1.5 flex-wrap">
                      {DICT_COLOR_OPTIONS.map((opt) => {
                        const selected = tg.color === opt.value;
                        return (
                          <button
                            key={opt.value}
                            type="button"
                            title={opt.name}
                            onClick={() => updateTagField(idx, 'color', opt.value)}
                            className={`w-5 h-5 rounded-full ${opt.swatchClass} flex items-center justify-center transition-transform ${
                              selected
                                ? 'ring-2 ring-offset-2 ring-[#0F172A] dark:ring-white dark:ring-offset-[#0E1422] scale-110'
                                : 'opacity-70 hover:opacity-100'
                            }`}
                          >
                            {selected && <Check className="w-3 h-3 text-white stroke-[2.5]" />}
                          </button>
                        );
                      })}
                    </div>

                    <div className="md:col-span-2 min-w-0">
                      <span
                        className={`inline-flex items-center gap-1.5 px-2 py-0.5 rounded-md border text-[11px] font-medium truncate max-w-full ${cMeta.pillClass}`}
                      >
                        <span className={`w-1.5 h-1.5 rounded-full shrink-0 ${cMeta.dotClass}`} />
                        <span className="truncate">{tg.label.trim() || '预览标签'}</span>
                      </span>
                    </div>

                    <div className="md:col-span-1 flex justify-end">
                      <button
                        type="button"
                        onClick={() => removeTagRow(idx)}
                        className="p-1.5 rounded-lg text-[#94A3B8] hover:text-rose-600 hover:bg-rose-50 dark:hover:bg-rose-950/40 transition-colors"
                        title="删除标签"
                      >
                        <Trash2 className="w-3.5 h-3.5" />
                      </button>
                    </div>
                  </div>
                );
              })}

              {tagsDraft.length === 0 && (
                <div className="py-8 text-center text-xs text-[#94A3B8]">
                  当前暂无业务标签，点击右上角「新增标签」或「恢复通用模板」添加
                </div>
              )}
            </div>
          </div>
            )}

            {activeDict === 'languages' && (
              <div className="ui-card overflow-hidden">
                <div className="px-6 py-4 border-b border-[#E2E8F0] dark:border-[#222B3C] flex items-start justify-between flex-wrap gap-4">
                  <div className="flex items-start gap-3">
                    <div className="w-9 h-9 rounded-xl bg-sky-50 dark:bg-sky-950/50 text-sky-600 dark:text-sky-400 flex items-center justify-center shrink-0">
                      <Languages className="w-4 h-4" />
                    </div>
                    <div>
                      <div className="flex items-center gap-2 flex-wrap">
                        <h2 className="text-[14.5px] font-semibold text-[#0F172A] dark:text-white">
                          常用翻译语言字典
                        </h2>
                        <Badge variant="neutral">{langsDraft.length} 种语言</Badge>
                        {langsDirty && (
                          <Badge variant="amber" dot>
                            未保存修改
                          </Badge>
                        )}
                      </div>
                      <p className="text-xs text-[#64748B] dark:text-[#94A3B8] mt-0.5 leading-relaxed">
                        配置收件箱发送栏的常用目标翻译语种（如 波兰语 / Polish）；中国区号客户将自动置为「原文发送」，境外无法识别国家时默认使用下方兜底语言。
                      </p>
                    </div>
                  </div>

                  <div className="flex items-center gap-2 shrink-0 flex-wrap">
                    <button
                      type="button"
                      onClick={() => setLangsDraft(DEFAULT_LANG_DICTIONARY.map((l) => ({ ...l })))}
                      className="h-8.5 px-3 rounded-lg text-xs font-medium text-[#64748B] hover:text-[#0F172A] dark:hover:text-white inline-flex items-center gap-1.5 transition-colors"
                    >
                      <RotateCcw className="w-3.5 h-3.5" />
                      <span>恢复默认模板</span>
                    </button>
                    <button
                      type="button"
                      onClick={addLangRow}
                      className="ui-btn-secondary h-8.5 px-3 text-xs"
                    >
                      <Plus className="w-3.5 h-3.5" />
                      <span>新增语言</span>
                    </button>
                    <button
                      type="button"
                      disabled={savingLangs}
                      onClick={handleSaveLangs}
                      className="ui-btn-primary h-8.5 px-4 text-xs"
                    >
                      <Save className="w-3.5 h-3.5" />
                      <span>{savingLangs ? '保存中...' : '保存语言字典'}</span>
                    </button>
                  </div>
                </div>

            <div className="p-5 space-y-2.5">
              <div className="hidden md:grid md:grid-cols-12 gap-3 px-3 text-[11px] font-semibold text-[#64748B] dark:text-[#94A3B8]">
                <div className="md:col-span-1">排序</div>
                <div className="md:col-span-4">中文简称（展示名）</div>
                <div className="md:col-span-4">目标语言指令名 / 英文名</div>
                <div className="md:col-span-2 text-center">境外兜底默认</div>
                <div className="md:col-span-1 text-right">删除</div>
              </div>

              {langsDraft.map((lang, idx) => (
                <div
                  key={`${idx}-${lang.sort_order}`}
                  className="grid grid-cols-1 md:grid-cols-12 gap-3 items-center p-3 rounded-xl bg-[#F8FAFC] dark:bg-[#0E1422] border border-[#E2E8F0] dark:border-[#1E293B]"
                >
                  <div className="md:col-span-1 flex items-center gap-1">
                    <button
                      type="button"
                      disabled={idx === 0}
                      onClick={() => moveLang(idx, -1)}
                      className="p-1 rounded hover:bg-white dark:hover:bg-[#1E293B] text-[#64748B] disabled:opacity-30"
                      title="上移"
                    >
                      <ArrowUp className="w-3.5 h-3.5" />
                    </button>
                    <button
                      type="button"
                      disabled={idx === langsDraft.length - 1}
                      onClick={() => moveLang(idx, 1)}
                      className="p-1 rounded hover:bg-white dark:hover:bg-[#1E293B] text-[#64748B] disabled:opacity-30"
                      title="下移"
                    >
                      <ArrowDown className="w-3.5 h-3.5" />
                    </button>
                  </div>

                  <div className="md:col-span-4">
                    <input
                      type="text"
                      maxLength={24}
                      value={lang.label}
                      onChange={(e) => updateLangField(idx, 'label', e.target.value)}
                      placeholder="例如：波兰语、英语"
                      className="ui-input h-8.5 text-xs"
                    />
                  </div>

                  <div className="md:col-span-4">
                    <input
                      type="text"
                      maxLength={32}
                      value={lang.code}
                      onChange={(e) => updateLangField(idx, 'code', e.target.value)}
                      placeholder="例如：Polish、English（支持中英文）"
                      className="ui-input h-8.5 text-xs font-mono"
                    />
                  </div>

                  <div className="md:col-span-2 flex justify-center">
                    <label className="inline-flex items-center gap-1.5 text-xs text-[#475569] dark:text-[#CBD5E1] cursor-pointer select-none">
                      <input
                        type="radio"
                        name="panel_default_lang"
                        checked={lang.is_default}
                        onChange={() => updateLangField(idx, 'is_default', true)}
                        className="accent-[#2563EB]"
                      />
                      <span>默认</span>
                    </label>
                  </div>

                  <div className="md:col-span-1 flex justify-end">
                    <button
                      type="button"
                      onClick={() => removeLangRow(idx)}
                      className="p-1.5 rounded-lg text-[#94A3B8] hover:text-rose-600 hover:bg-rose-50 dark:hover:bg-rose-950/40 transition-colors"
                      title="删除语言"
                    >
                      <Trash2 className="w-3.5 h-3.5" />
                    </button>
                  </div>
                </div>
              ))}
            </div>
          </div>
            )}
          </div>
        </main>
      </div>
    </div>
  );
};
