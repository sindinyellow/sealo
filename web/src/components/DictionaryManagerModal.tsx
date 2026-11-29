import React, { useEffect, useState } from 'react';
import {
  X,
  Plus,
  Trash2,
  ArrowUp,
  ArrowDown,
  RotateCcw,
  Layers,
  Tag,
  Languages,
  Check,
  Save,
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
import { SelectField } from './ui/Primitives';
import { toast } from './ui/Toast';

export const DictionaryManagerModal: React.FC = () => {
  const {
    user,
    dictModalState,
    closeDictModal,
    stageDict,
    tagDict,
    langDict,
    setStageDict,
    setTagDict,
    setLangDict,
  } = useAppStore();

  const [activeTab, setActiveTab] = useState<'stages' | 'tags' | 'languages'>('stages');
  const [stagesDraft, setStagesDraft] = useState<StageDictItem[]>([]);
  const [tagsDraft, setTagsDraft] = useState<TagDictItem[]>([]);
  const [langsDraft, setLangsDraft] = useState<LangDictItem[]>([]);
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    if (dictModalState.open) {
      setActiveTab(dictModalState.tab);
      setStagesDraft(stageDict.map((s) => ({ ...s })));
      setTagsDraft(tagDict.map((t) => ({ ...t })));
      setLangsDraft(langDict.map((l) => ({ ...l })));
    }
  }, [dictModalState.open, dictModalState.tab, stageDict, tagDict, langDict]);

  useEffect(() => {
    if (!dictModalState.open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') closeDictModal();
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [dictModalState.open, closeDictModal]);

  if (!dictModalState.open || user?.role !== 'admin') return null;

  // --- Stage Handlers ---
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
    setSaving(true);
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
      closeDictModal();
    } catch (err: any) {
      toast.error(err.message || '保存跟进阶段字典失败');
    } finally {
      setSaving(false);
    }
  };

  // --- Tag Handlers ---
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
      toast.error('最多支持配置 24 个快捷标签');
      return;
    }
    const paletteCycle: DictColor[] = [
      'blue',
      'indigo',
      'emerald',
      'amber',
      'rose',
      'violet',
      'cyan',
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
    setSaving(true);
    try {
      const res = await apiFetch<{ tags: TagDictItem[] }>('/api/v1/dictionaries/tags', {
        method: 'PUT',
        body: JSON.stringify({ tags: nonEmpty }),
      });
      setTagDict(res.tags);
      toast.success('快捷客户标签字典已保存');
      closeDictModal();
    } catch (err: any) {
      toast.error(err.message || '保存快捷标签字典失败');
    } finally {
      setSaving(false);
    }
  };

  // --- Language Handlers ---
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
    setSaving(true);
    try {
      const res = await apiFetch<{ languages: LangDictItem[] }>(
        '/api/v1/dictionaries/languages',
        {
          method: 'PUT',
          body: JSON.stringify({ languages: cleaned }),
        }
      );
      setLangDict(res.languages);
      toast.success('常用翻译语言字典已保存');
      closeDictModal();
    } catch (err: any) {
      toast.error(err.message || '保存常用翻译语言字典失败');
    } finally {
      setSaving(false);
    }
  };

  return (
    <div
      onClick={closeDictModal}
      className="fixed inset-0 z-[130] bg-slate-950/55 backdrop-blur-[2px] flex items-center justify-center p-4"
    >
      <div
        onClick={(e) => e.stopPropagation()}
        className="w-full max-w-4xl max-h-[88vh] rounded-2xl bg-white dark:bg-[#121826] border border-[#E2E8F0] dark:border-[#243047] shadow-2xl flex flex-col overflow-hidden"
      >
        {/* 弹窗顶栏 */}
        <div className="px-6 py-4 border-b border-[#E2E8F0] dark:border-[#222B3C] flex items-center justify-between gap-4 shrink-0">
          <div className="flex items-center gap-4">
            <h2 className="text-[16px] font-semibold text-[#0F172A] dark:text-white">
              自定义业务字典配置
            </h2>
            <div className="inline-flex p-0.5 rounded-lg bg-[#F1F5F9] dark:bg-[#0D121D] border border-[#E2E8F0] dark:border-[#222B3C]">
              <button
                type="button"
                onClick={() => setActiveTab('stages')}
                className={`h-7 px-3 rounded-md text-xs font-medium inline-flex items-center gap-1.5 transition-all ${
                  activeTab === 'stages'
                    ? 'bg-white dark:bg-[#192234] text-[#2563EB] dark:text-[#60A5FA] shadow-sm font-semibold'
                    : 'text-[#64748B] hover:text-[#0F172A] dark:hover:text-white'
                }`}
              >
                <Layers className="w-3.5 h-3.5" />
                <span>跟进阶段漏斗 ({stagesDraft.length})</span>
              </button>
              <button
                type="button"
                onClick={() => setActiveTab('tags')}
                className={`h-7 px-3 rounded-md text-xs font-medium inline-flex items-center gap-1.5 transition-all ${
                  activeTab === 'tags'
                    ? 'bg-white dark:bg-[#192234] text-[#2563EB] dark:text-[#60A5FA] shadow-sm font-semibold'
                    : 'text-[#64748B] hover:text-[#0F172A] dark:hover:text-white'
                }`}
              >
                <Tag className="w-3.5 h-3.5" />
                <span>客户业务标签 ({tagsDraft.length})</span>
              </button>
              <button
                type="button"
                onClick={() => setActiveTab('languages')}
                className={`h-7 px-3 rounded-md text-xs font-medium inline-flex items-center gap-1.5 transition-all ${
                  activeTab === 'languages'
                    ? 'bg-white dark:bg-[#192234] text-[#2563EB] dark:text-[#60A5FA] shadow-sm font-semibold'
                    : 'text-[#64748B] hover:text-[#0F172A] dark:hover:text-white'
                }`}
              >
                <Languages className="w-3.5 h-3.5" />
                <span>常用翻译语言 ({langsDraft.length})</span>
              </button>
            </div>
          </div>

          <button
            type="button"
            onClick={closeDictModal}
            className="p-1.5 rounded-lg text-[#94A3B8] hover:text-[#0F172A] dark:hover:text-white hover:bg-[#F1F5F9] dark:hover:bg-[#1E293B] transition-colors"
          >
            <X className="w-4 h-4" />
          </button>
        </div>

        {/* 主体内容区 */}
        {activeTab === 'stages' ? (
          <>
            <div className="px-6 py-3 bg-[#F8FAFC] dark:bg-[#0F1522] border-b border-[#E2E8F0] dark:border-[#222B3C] text-xs text-[#64748B] dark:text-[#94A3B8] leading-relaxed">
              自定义团队客户跟进节点、语义配色与顺序。绑定「统计归类」后，经营看板的成交转化率与坐席龙虎榜将自动精准聚合；删除阶段时，原阶段客户会自动归入新客默认阶段。
            </div>

            <div className="flex-1 overflow-y-auto px-6 py-4 space-y-2.5">
              <div className="hidden md:grid grid-cols-12 gap-3 px-2 pb-1 text-[11px] font-semibold text-[#64748B]">
                <div className="col-span-1">排序</div>
                <div className="col-span-4">阶段显示名称与预览</div>
                <div className="col-span-3">胶囊语义配色</div>
                <div className="col-span-2">看板漏斗归类</div>
                <div className="col-span-2 text-right">默认进线 / 操作</div>
              </div>

              {stagesDraft.map((st, idx) => {
                const cMeta = getColorMeta(st.color);
                return (
                  <div
                    key={st.key || `new-${idx}`}
                    className="grid grid-cols-1 md:grid-cols-12 gap-3 items-center p-2.5 rounded-xl bg-[#F8FAFC]/80 dark:bg-[#0E1422] border border-[#E2E8F0] dark:border-[#222B3C]"
                  >
                    {/* 排序 */}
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

                    {/* 阶段名称输入 + 圆点预览 */}
                    <div className="md:col-span-4 flex items-center gap-2">
                      <span
                        className={`w-2.5 h-2.5 rounded-full shrink-0 ${cMeta.dotClass}`}
                      />
                      <input
                        type="text"
                        maxLength={24}
                        value={st.label}
                        onChange={(e) => updateStageField(idx, 'label', e.target.value)}
                        placeholder="输入阶段名（如：寄样测试中）"
                        className="w-full h-8 px-2.5 text-xs font-medium rounded-lg border border-[#CBD5E1] dark:border-[#2A3548] bg-white dark:bg-[#121826] text-[#0F172A] dark:text-white focus:outline-none focus:border-[#2563EB]"
                      />
                    </div>

                    {/* 8 色选择器 */}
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

                    {/* 漏斗统计归类 */}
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

                    {/* 默认进线 + 删除 */}
                    <div className="md:col-span-2 flex items-center justify-end gap-2">
                      <button
                        type="button"
                        onClick={() => updateStageField(idx, 'is_default', true)}
                        className={`h-7 px-2.5 rounded-lg border text-[11px] font-medium inline-flex items-center gap-1 transition-all ${
                          st.is_default
                            ? 'border-[#93C5FD] bg-[#EFF6FF] text-[#1D4ED8] dark:bg-[#1E3A8A]/45 dark:border-[#2563EB] dark:text-[#93C5FD]'
                            : 'border-[#E2E8F0] dark:border-[#28354C] bg-white dark:bg-[#151E30] text-[#64748B] hover:border-[#93C5FD] hover:text-[#2563EB]'
                        }`}
                        title="设为新买家进线自动赋予的初始阶段"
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

            <div className="px-6 py-4 bg-[#F8FAFC] dark:bg-[#0F1522] border-t border-[#E2E8F0] dark:border-[#222B3C] flex items-center justify-between flex-wrap gap-3 shrink-0">
              <div className="flex items-center gap-2">
                <button
                  type="button"
                  onClick={addStageRow}
                  className="ui-btn-secondary h-8.5 px-3 text-xs"
                >
                  <Plus className="w-3.5 h-3.5" />
                  <span>新增跟进阶段</span>
                </button>
                <button
                  type="button"
                  onClick={() =>
                    setStagesDraft(DEFAULT_STAGE_DICTIONARY.map((s) => ({ ...s })))
                  }
                  className="h-8.5 px-3 rounded-lg text-xs font-medium text-[#64748B] hover:text-[#0F172A] dark:hover:text-white inline-flex items-center gap-1.5 transition-colors"
                >
                  <RotateCcw className="w-3.5 h-3.5" />
                  <span>恢复外贸标准 6 步模板</span>
                </button>
              </div>

              <div className="flex items-center gap-2.5">
                <button
                  type="button"
                  onClick={closeDictModal}
                  className="ui-btn-secondary h-8.5 px-4 text-xs"
                >
                  取消
                </button>
                <button
                  type="button"
                  disabled={saving}
                  onClick={handleSaveStages}
                  className="ui-btn-primary h-8.5 px-4 text-xs"
                >
                  <Save className="w-3.5 h-3.5" />
                  <span>{saving ? '保存中...' : '保存阶段字典'}</span>
                </button>
              </div>
            </div>
          </>
        ) : activeTab === 'tags' ? (
          <>
            <div className="px-6 py-3 bg-[#F8FAFC] dark:bg-[#0F1522] border-b border-[#E2E8F0] dark:border-[#222B3C] text-xs text-[#64748B] dark:text-[#94A3B8] leading-relaxed">
              统一维护企业标准「客户业务标签字典」与专属配色（纯字典规范模式）。全团队坐席可在聊天顶栏「贴标」下拉框与右侧档案栏一键勾选打标，删除字典项时会自动从存量客户身上清理。
            </div>

            <div className="flex-1 overflow-y-auto px-6 py-4 space-y-2.5">
              <div className="hidden md:grid grid-cols-12 gap-3 px-2 pb-1 text-[11px] font-semibold text-[#64748B]">
                <div className="col-span-1">排序</div>
                <div className="col-span-4">业务标签名称</div>
                <div className="col-span-4">标签配色</div>
                <div className="col-span-2">实时样式预览</div>
                <div className="col-span-1 text-right">操作</div>
              </div>

              {tagsDraft.map((tg, idx) => {
                const cMeta = getColorMeta(tg.color);
                return (
                  <div
                    key={`tag-${idx}`}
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
                        placeholder="输入快捷标签名（如：KA商超客户）"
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

                    <div className="md:col-span-2">
                      <span
                        className={`inline-flex px-2 py-0.5 rounded-md border text-[11px] font-medium truncate max-w-full ${cMeta.pillClass}`}
                      >
                        {tg.label.trim() || '预览标签'}
                      </span>
                    </div>

                    <div className="md:col-span-1 flex justify-end">
                      <button
                        type="button"
                        onClick={() => removeTagRow(idx)}
                        className="p-1.5 rounded-lg text-[#94A3B8] hover:text-rose-600 hover:bg-rose-50 dark:hover:bg-rose-950/40 transition-colors"
                        title="删除快捷标签"
                      >
                        <Trash2 className="w-3.5 h-3.5" />
                      </button>
                    </div>
                  </div>
                );
              })}

              {tagsDraft.length === 0 && (
                <div className="py-10 text-center text-xs text-[#94A3B8]">
                  当前暂无预置快捷标签，点击左下方「新增快捷标签」添加
                </div>
              )}
            </div>

            <div className="px-6 py-4 bg-[#F8FAFC] dark:bg-[#0F1522] border-t border-[#E2E8F0] dark:border-[#222B3C] flex items-center justify-between flex-wrap gap-3 shrink-0">
              <div className="flex items-center gap-2">
                <button
                  type="button"
                  onClick={addTagRow}
                  className="ui-btn-secondary h-8.5 px-3 text-xs"
                >
                  <Plus className="w-3.5 h-3.5" />
                  <span>新增快捷标签</span>
                </button>
                <button
                  type="button"
                  onClick={() => setTagsDraft(DEFAULT_TAG_DICTIONARY.map((t) => ({ ...t })))}
                  className="h-8.5 px-3 rounded-lg text-xs font-medium text-[#64748B] hover:text-[#0F172A] dark:hover:text-white inline-flex items-center gap-1.5 transition-colors"
                >
                  <RotateCcw className="w-3.5 h-3.5" />
                  <span>恢复默认标签模板</span>
                </button>
              </div>

              <div className="flex items-center gap-2.5">
                <button
                  type="button"
                  onClick={closeDictModal}
                  className="ui-btn-secondary h-8.5 px-4 text-xs"
                >
                  取消
                </button>
                <button
                  type="button"
                  disabled={saving}
                  onClick={handleSaveTags}
                  className="ui-btn-primary h-8.5 px-4 text-xs"
                >
                  <Save className="w-3.5 h-3.5" />
                  <span>{saving ? '保存中...' : '保存标签字典'}</span>
                </button>
              </div>
            </div>
          </>
        ) : (
          <>
            <div className="flex-1 overflow-y-auto px-6 py-4 space-y-2.5">
              <div className="text-xs text-[#64748B] dark:text-[#94A3B8] mb-3 leading-relaxed">
                设置收件箱底部「译为：...」语言字典；「原文发送」与「自定义语言发送」始终内置置顶。中国区号联系人在未手动指定时默认原文直发，境外未知国家使用勾选了「默认」的语言。
              </div>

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
                      placeholder="例如：Polish、English"
                      className="ui-input h-8.5 text-xs font-mono"
                    />
                  </div>

                  <div className="md:col-span-2 flex justify-center">
                    <label className="inline-flex items-center gap-1.5 text-xs text-[#475569] dark:text-[#CBD5E1] cursor-pointer select-none">
                      <input
                        type="radio"
                        name="modal_default_lang"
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

            <div className="px-6 py-4 bg-[#F8FAFC] dark:bg-[#0F1522] border-t border-[#E2E8F0] dark:border-[#222B3C] flex items-center justify-between flex-wrap gap-3 shrink-0">
              <div className="flex items-center gap-2">
                <button
                  type="button"
                  onClick={addLangRow}
                  className="ui-btn-secondary h-8.5 px-3 text-xs"
                >
                  <Plus className="w-3.5 h-3.5" />
                  <span>新增翻译语言</span>
                </button>
                <button
                  type="button"
                  onClick={() => setLangsDraft(DEFAULT_LANG_DICTIONARY.map((l) => ({ ...l })))}
                  className="h-8.5 px-3 rounded-lg text-xs font-medium text-[#64748B] hover:text-[#0F172A] dark:hover:text-white inline-flex items-center gap-1.5 transition-colors"
                >
                  <RotateCcw className="w-3.5 h-3.5" />
                  <span>恢复默认语言模板</span>
                </button>
              </div>

              <div className="flex items-center gap-2.5">
                <button
                  type="button"
                  onClick={closeDictModal}
                  className="ui-btn-secondary h-8.5 px-4 text-xs"
                >
                  取消
                </button>
                <button
                  type="button"
                  disabled={saving}
                  onClick={handleSaveLangs}
                  className="ui-btn-primary h-8.5 px-4 text-xs"
                >
                  <Save className="w-3.5 h-3.5" />
                  <span>{saving ? '保存中...' : '保存语言字典'}</span>
                </button>
              </div>
            </div>
          </>
        )}
      </div>
    </div>
  );
};
