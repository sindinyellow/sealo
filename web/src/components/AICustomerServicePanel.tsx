import React, { useEffect, useRef, useState } from 'react';
import {
  Sparkles,
  BookOpen,
  MessageSquareText,
  Sliders,
  ScrollText,
  Plus,
  Upload,
  Search,
  RefreshCw,
  Trash2,
  Pencil,
  Layers,
  CheckCircle2,
  AlertTriangle,
  Send,
  Bot,
  ShieldAlert,
  Download,
  FolderPlus,
  Cpu,
  ChevronDown,
  ChevronUp,
  Eye,
  RotateCcw,
  Copy,
  Zap,
} from 'lucide-react';
import {
  AIConfig,
  AIRunLog,
  apiFetch,
  apiUpload,
  KnowledgeCategory,
  KnowledgeChunk,
  KnowledgeItem,
  KnowledgeOverview,
  KnowledgeSearchResult,
  PlaygroundResult,
  ToolTrace,
} from '../lib/api';
import { useAppStore } from '../stores/appStore';
import { FALLBACK_DEFAULT_AUTO_REPLY_PROMPT } from './settings/types';
import {
  Badge,
  Modal,
  SegmentedTabs,
  SelectField,
  StatCard,
  Switch,
} from './ui/Primitives';
import { toast } from './ui/Toast';

type SubTab = 'kb' | 'playground' | 'policy' | 'logs';

interface SimChatTurn {
  id: number;
  direction: 'in' | 'out';
  content: string;
  zhTranslation?: string;
  bubbleBadge?: string;
  needHuman?: boolean;
  handoffReason?: string;
  shieldBlocked?: boolean;
  shieldReason?: string;
  shieldToken?: string;
  isDemo?: boolean;
}

const EMBED_PRESETS = [
  {
    label: '硅基流动 · BGE-M3',
    baseUrl: 'https://api.siliconflow.cn/v1',
    model: 'BAAI/bge-m3',
  },
  {
    label: '阿里云百炼 · v3',
    baseUrl: 'https://dashscope.aliyuncs.com/compatible-mode/v1',
    model: 'text-embedding-v3',
  },
  {
    label: 'OpenAI · 3-small',
    baseUrl: 'https://api.openai.com/v1',
    model: 'text-embedding-3-small',
  },
  {
    label: '本地 Ollama · BGE-M3',
    baseUrl: 'http://localhost:11434/v1',
    model: 'bge-m3',
  },
];

const PLAYGROUND_LANG_OPTIONS = [
  { label: '英语 · 美国 (US)', lang: 'English', cc: 'US' },
  { label: '葡语 · 巴西 (BR)', lang: 'Portuguese', cc: 'BR' },
  { label: '西语 · 墨西哥 (MX)', lang: 'Spanish', cc: 'MX' },
  { label: '阿语 · 阿联酋 (AE)', lang: 'Arabic', cc: 'AE' },
  { label: '德语 · 德国 (DE)', lang: 'German', cc: 'DE' },
  { label: '中文 · 原文直发', lang: '__RAW__', cc: 'CN' },
];

const SAMPLE_BUYER_QUERIES = [
  'How much for 100 pcs?',
  'Hello, what is the MOQ and lead time for X200?',
  'Olá! Vocês enviam amostras? Qual é o prazo de entrega?',
  'Give me your bottom price and 90 days credit terms.',
];

export const AICustomerServicePanel: React.FC = () => {
  const { companyName } = useAppStore();
  const [subTab, setSubTab] = useState<SubTab>('kb');

  // Overview & KB list state
  const [overview, setOverview] = useState<KnowledgeOverview | null>(null);
  const [items, setItems] = useState<KnowledgeItem[]>([]);
  const [loadingKB, setLoadingKB] = useState(false);
  const [selectedCategory, setSelectedCategory] = useState<string>('all');
  const [filterType, setFilterType] = useState<string>('all');
  const [filterEmbed, setFilterEmbed] = useState<string>('all');
  const [searchQuery, setSearchQuery] = useState('');
  const [selectedIds, setSelectedIds] = useState<number[]>([]);
  const [reindexing, setReindexing] = useState(false);

  // Category modals
  const [catModalOpen, setCatModalOpen] = useState(false);
  const [editingCat, setEditingCat] = useState<KnowledgeCategory | null>(null);
  const [catName, setCatName] = useState('');
  const [catColor, setCatColor] = useState('blue');
  const [savingCat, setSavingCat] = useState(false);

  // Item create/edit modal
  const [itemModalOpen, setItemModalOpen] = useState(false);
  const [editingItem, setEditingItem] = useState<KnowledgeItem | null>(null);
  const [itemType, setItemType] = useState<'faq' | 'article'>('faq');
  const [itemCategory, setItemCategory] = useState('产品与规格');
  const [itemTitle, setItemTitle] = useState('');
  const [itemAliases, setItemAliases] = useState('');
  const [itemKeywords, setItemKeywords] = useState('');
  const [itemContent, setItemContent] = useState('');
  const [itemEnabled, setItemEnabled] = useState(true);
  const [savingItem, setSavingItem] = useState(false);

  // Chunk inspector modal
  const [chunkModalOpen, setChunkModalOpen] = useState(false);
  const [inspectingItem, setInspectingItem] = useState<KnowledgeItem | null>(null);
  const [inspectingChunks, setInspectingChunks] = useState<KnowledgeChunk[]>([]);
  const [loadingChunks, setLoadingChunks] = useState(false);

  // Batch import modal
  const [importModalOpen, setImportModalOpen] = useState(false);
  const [importMode, setImportMode] = useState<'file' | 'paste'>('file');
  const [importFile, setImportFile] = useState<File | null>(null);
  const [importPasteFormat, setImportPasteFormat] = useState<'paste.md' | 'paste.csv' | 'paste.txt'>('paste.md');
  const [importPasteText, setImportPasteText] = useState('');
  const [importDefaultCat, setImportDefaultCat] = useState('产品与规格');
  const [importing, setImporting] = useState(false);

  // Playground state
  const [simLangIdx, setSimLangIdx] = useState(0);
  const [simCategoryFilter, setSimCategoryFilter] = useState('');
  const [simTurns, setSimTurns] = useState<SimChatTurn[]>([]);
  const [simInput, setSimInput] = useState('');
  const [simRunning, setSimRunning] = useState(false);
  const [simHits, setSimHits] = useState<KnowledgeSearchResult[]>([]);
  const [simTraces, setSimTraces] = useState<ToolTrace[]>([]);
  const [simMode, setSimMode] = useState<string>('');
  const [simDuration, setSimDuration] = useState<number>(0);
  const simTimersRef = useRef<number[]>([]);

  // Policy & Embedding config state
  const [aiConfig, setAiConfig] = useState<AIConfig | null>(null);
  const [defaultPrompt, setDefaultPrompt] = useState(FALLBACK_DEFAULT_AUTO_REPLY_PROMPT);
  const [previewPromptMode, setPreviewPromptMode] = useState(false);
  const [savingPolicy, setSavingPolicy] = useState(false);
  const [testingEmbed, setTestingEmbed] = useState(false);
  const [embedTestRes, setEmbedTestRes] = useState<{ ok: boolean; message: string } | null>(null);
  const promptRef = useRef<HTMLTextAreaElement | null>(null);

  // Audit logs state
  const [runs, setRuns] = useState<AIRunLog[]>([]);
  const [loadingRuns, setLoadingRuns] = useState(false);
  const [logProfileFilter, setLogProfileFilter] = useState<'all' | 'customer_auto_reply' | 'internal_copilot'>('customer_auto_reply');
  const [expandedRunIds, setExpandedRunIds] = useState<Record<number, boolean>>({});

  const loadOverview = async () => {
    try {
      const res = await apiFetch<KnowledgeOverview>('/api/v1/knowledge/overview');
      setOverview(res);
      return res;
    } catch {
      return null;
    }
  };

  const loadItems = async () => {
    setLoadingKB(true);
    try {
      const params = new URLSearchParams();
      if (selectedCategory !== 'all') params.set('category', selectedCategory);
      if (filterType !== 'all') params.set('item_type', filterType);
      if (filterEmbed !== 'all') params.set('embed_status', filterEmbed);
      if (searchQuery.trim()) params.set('q', searchQuery.trim());
      const qs = params.toString() ? `?${params.toString()}` : '';
      const res = await apiFetch<{ items: KnowledgeItem[] }>(`/api/v1/knowledge/items${qs}`);
      setItems(res.items || []);
    } catch (err: any) {
      toast.error(err.message || '加载知识库列表失败');
    } finally {
      setLoadingKB(false);
    }
  };

  const loadAIConfig = async () => {
    try {
      const res = await apiFetch<{
        ai_config: AIConfig;
        default_auto_reply_system_prompt?: string;
      }>('/api/v1/ai/config');
      const def = res.default_auto_reply_system_prompt?.trim() || FALLBACK_DEFAULT_AUTO_REPLY_PROMPT;
      setDefaultPrompt(def);
      setAiConfig({
        ...res.ai_config,
        auto_reply_system_prompt: res.ai_config.auto_reply_system_prompt?.trim() || def,
        human_like_reply: res.ai_config.human_like_reply ?? true,
        max_reply_bubbles: res.ai_config.max_reply_bubbles ?? 3,
        inter_bubble_delay_ms: res.ai_config.inter_bubble_delay_ms ?? 1200,
        embedding_model: res.ai_config.embedding_model || 'BAAI/bge-m3',
        knowledge_top_k: res.ai_config.knowledge_top_k || 5,
        knowledge_min_score: res.ai_config.knowledge_min_score || 0.25,
      });
    } catch {
      // ignore
    }
  };

  const loadRuns = async (profile = logProfileFilter) => {
    setLoadingRuns(true);
    try {
      const q = profile === 'all' ? '' : `&profile=${encodeURIComponent(profile)}`;
      const res = await apiFetch<{ runs: AIRunLog[] }>(`/api/v1/ai/runs?limit=30${q}`);
      setRuns(res.runs || []);
    } catch {
      // ignore
    } finally {
      setLoadingRuns(false);
    }
  };

  const clearSimTimers = () => {
    simTimersRef.current.forEach((tid) => window.clearTimeout(tid));
    simTimersRef.current = [];
  };

  useEffect(() => {
    loadOverview();
    loadAIConfig();
    return () => clearSimTimers();
  }, []);

  useEffect(() => {
    loadItems();
  }, [selectedCategory, filterType, filterEmbed]);

  useEffect(() => {
    if (subTab === 'logs') {
      loadRuns(logProfileFilter);
    }
  }, [subTab, logProfileFilter]);

  useEffect(() => {
    if (!overview?.reindex?.running) return;
    const timer = window.setInterval(() => {
      loadOverview().then((next) => {
        if (next && !next.reindex.running) {
          loadItems();
        }
      });
    }, 1500);
    return () => window.clearInterval(timer);
  }, [overview?.reindex?.running]);

  const categories = overview?.categories || [];
  const defaultCatName = categories[0]?.name || '产品与规格';

  const openCreateItem = () => {
    setEditingItem(null);
    setItemType('faq');
    setItemCategory(selectedCategory !== 'all' ? selectedCategory : defaultCatName);
    setItemTitle('');
    setItemAliases('');
    setItemKeywords('');
    setItemContent('');
    setItemEnabled(true);
    setItemModalOpen(true);
  };

  const openEditItem = (it: KnowledgeItem) => {
    setEditingItem(it);
    setItemType(it.item_type);
    setItemCategory(it.category || defaultCatName);
    setItemTitle(it.title);
    setItemAliases(it.aliases || '');
    setItemKeywords(it.keywords || '');
    setItemContent(it.content);
    setItemEnabled(it.enabled);
    setItemModalOpen(true);
  };

  const handleSaveItem = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!itemTitle.trim() || !itemContent.trim()) {
      toast.error('请完整填写知识标题（或标准问）与正文内容');
      return;
    }
    setSavingItem(true);
    try {
      const payload = {
        item_type: itemType,
        category: itemCategory.trim() || defaultCatName,
        title: itemTitle.trim(),
        aliases: itemAliases.trim(),
        keywords: itemKeywords.trim(),
        content: itemContent.trim(),
        enabled: itemEnabled,
      };
      if (editingItem) {
        await apiFetch(`/api/v1/knowledge/items/${editingItem.id}`, {
          method: 'PUT',
          body: JSON.stringify(payload),
        });
        toast.success('知识条目已更新并完成切片索引');
      } else {
        await apiFetch('/api/v1/knowledge/items', {
          method: 'POST',
          body: JSON.stringify(payload),
        });
        toast.success('知识条目已入库并完成切片索引');
      }
      setItemModalOpen(false);
      await Promise.all([loadOverview(), loadItems()]);
    } catch (err: any) {
      toast.error(err.message || '保存知识条目失败');
    } finally {
      setSavingItem(false);
    }
  };

  const handleToggleItem = async (it: KnowledgeItem, enabled: boolean) => {
    try {
      await apiFetch(`/api/v1/knowledge/items/${it.id}/toggle`, {
        method: 'PATCH',
        body: JSON.stringify({ enabled }),
      });
      setItems((prev) => prev.map((row) => (row.id === it.id ? { ...row, enabled } : row)));
      loadOverview();
      toast.info(enabled ? '已启用该知识条目' : '已停用该知识条目');
    } catch (err: any) {
      toast.error(err.message || '切换状态失败');
    }
  };

  const handleDeleteItem = async (it: KnowledgeItem) => {
    try {
      await apiFetch(`/api/v1/knowledge/items/${it.id}`, { method: 'DELETE' });
      setSelectedIds((prev) => prev.filter((id) => id !== it.id));
      toast.success('已删除知识条目');
      await Promise.all([loadOverview(), loadItems()]);
    } catch (err: any) {
      toast.error(err.message || '删除失败');
    }
  };

  const handleBatchDelete = async () => {
    if (selectedIds.length === 0) return;
    try {
      await apiFetch('/api/v1/knowledge/items/batch-delete', {
        method: 'POST',
        body: JSON.stringify({ ids: selectedIds }),
      });
      toast.success(`已批量删除 ${selectedIds.length} 条知识`);
      setSelectedIds([]);
      await Promise.all([loadOverview(), loadItems()]);
    } catch (err: any) {
      toast.error(err.message || '批量删除失败');
    }
  };

  const openChunkInspector = async (it: KnowledgeItem) => {
    setInspectingItem(it);
    setInspectingChunks([]);
    setChunkModalOpen(true);
    setLoadingChunks(true);
    try {
      const res = await apiFetch<{ item: KnowledgeItem; chunks: KnowledgeChunk[] }>(
        `/api/v1/knowledge/items/${it.id}`
      );
      setInspectingItem(res.item);
      setInspectingChunks(res.chunks || []);
    } catch (err: any) {
      toast.error(err.message || '读取切片详情失败');
    } finally {
      setLoadingChunks(false);
    }
  };

  const handleSaveCategory = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!catName.trim()) {
      toast.error('请输入分类名称');
      return;
    }
    setSavingCat(true);
    try {
      if (editingCat) {
        await apiFetch(`/api/v1/knowledge/categories/${editingCat.id}`, {
          method: 'PATCH',
          body: JSON.stringify({ name: catName.trim(), color: catColor }),
        });
        if (selectedCategory === editingCat.name) {
          setSelectedCategory(catName.trim());
        }
        toast.success('分类已更新');
      } else {
        await apiFetch('/api/v1/knowledge/categories', {
          method: 'POST',
          body: JSON.stringify({ name: catName.trim(), color: catColor }),
        });
        toast.success('分类已创建');
      }
      setCatModalOpen(false);
      await Promise.all([loadOverview(), loadItems()]);
    } catch (err: any) {
      toast.error(err.message || '保存分类失败');
    } finally {
      setSavingCat(false);
    }
  };

  const handleDeleteCategory = async (cat: KnowledgeCategory) => {
    try {
      await apiFetch(`/api/v1/knowledge/categories/${cat.id}`, { method: 'DELETE' });
      if (selectedCategory === cat.name) {
        setSelectedCategory('all');
      }
      toast.info(`已删除分类「${cat.name}」，原有条目已自动归入「默认分类」`);
      await Promise.all([loadOverview(), loadItems()]);
    } catch (err: any) {
      toast.error(err.message || '删除分类失败');
    }
  };

  const handleTriggerReindex = async (forceAll: boolean) => {
    setReindexing(true);
    try {
      const res = await apiFetch<{ started: boolean; queued: number }>(
        '/api/v1/knowledge/reindex',
        {
          method: 'POST',
          body: JSON.stringify({ force_all: forceAll }),
        }
      );
      if (res.started) {
        toast.success(`已启动后台向量化任务，共 ${res.queued} 条知识`);
      } else if (res.queued > 0) {
        toast.info(`向量化任务正在运行中，剩余 ${res.queued} 条`);
      } else {
        toast.info('所有启用知识均已是最新向量索引');
      }
      await loadOverview();
    } catch (err: any) {
      toast.error(err.message || '触发向量索引失败');
    } finally {
      setReindexing(false);
    }
  };

  const handleImportSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setImporting(true);
    try {
      let res: { imported_count: number; reindex_started?: boolean; reindex_queued?: number };
      if (importMode === 'file') {
        if (!importFile) {
          toast.error('请先选择要导入的 CSV / MD / TXT 文件');
          setImporting(false);
          return;
        }
        const fd = new FormData();
        fd.append('file', importFile);
        fd.append('default_category', importDefaultCat);
        res = await apiUpload('/api/v1/knowledge/import', fd);
      } else {
        if (!importPasteText.trim()) {
          toast.error('请粘贴要导入的知识文本');
          setImporting(false);
          return;
        }
        res = await apiFetch('/api/v1/knowledge/import', {
          method: 'POST',
          body: JSON.stringify({
            filename: importPasteFormat,
            content: importPasteText,
            default_category: importDefaultCat,
          }),
        });
      }
      toast.success(
        `成功导入 ${res.imported_count} 条知识${
          res.reindex_started ? `，正在后台生成 ${res.reindex_queued} 条向量索引` : ''
        }`
      );
      setImportModalOpen(false);
      setImportFile(null);
      setImportPasteText('');
      await Promise.all([loadOverview(), loadItems()]);
    } catch (err: any) {
      toast.error(err.message || '批量导入失败');
    } finally {
      setImporting(false);
    }
  };

  const downloadImportTemplate = (kind: 'csv' | 'md') => {
    const content =
      kind === 'csv'
        ? '\uFEFF问题,答案,分类,关键词,相似问法,类型\n"X200 最小起订量是多少？","X200 常规现货起订量（MOQ）为 500 件；支持混批 2 种颜色，常规交期 15 个工作日。","价格与MOQ","X200,MOQ,起订量","What is X200 MOQ? | minimo X200","faq"\n"支持哪些质保与认证？","全系列产品通过 CE 与 RoHS 认证，提供 12 个月质量保修（非人为损坏免费补发配件）。","售后与质保","CE,RoHS,质保,保修","warranty policy","faq"\n'
        : '# X200 工业便携电源产品手册\n\n## 核心参数与包装\n- 型号：X200 Pro\n- 容量：2000Wh 磷酸铁锂电芯\n- 认证：CE / FCC / UN38.3 危险品海运认证\n\n## 交期与起订量\n标准订单 MOQ 为 500 台，大货生产周期为收到定金后 15-18 个工作日。\n\n---\n\nQ: 支持 OEM 丝印定制 Logo 吗？\n分类: 产品与规格\n关键词: OEM, Logo, 定制\n相似问法: custom logo / OEM branding\nA: 支持单色或双色丝印定制 Logo，OEM 定制最低起订量为 1000 台，需提供 AI 或矢量源文件。\n';
    const blob = new Blob([content], { type: 'text/plain;charset=utf-8' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = kind === 'csv' ? 'sealo_knowledge_template.csv' : 'sealo_knowledge_template.md';
    document.body.appendChild(a);
    a.click();
    document.body.removeChild(a);
    URL.revokeObjectURL(url);
  };

  const handleRunPlayground = async (textOverride?: string) => {
    const q = (textOverride ?? simInput).trim();
    if (!q || simRunning) return;
    const langOpt = PLAYGROUND_LANG_OPTIONS[simLangIdx] || PLAYGROUND_LANG_OPTIONS[0];
    const historyPayload = simTurns.map((t) => ({ direction: t.direction, content: t.content }));

    const userTurnId = Date.now();
    setSimTurns((prev) => [...prev, { id: userTurnId, direction: 'in', content: q }]);
    if (!textOverride) setSimInput('');
    setSimRunning(true);

    try {
      const res = await apiFetch<PlaygroundResult>('/api/v1/knowledge/playground', {
        method: 'POST',
        body: JSON.stringify({
          query: q,
          history: historyPayload,
          target_lang: langOpt.lang,
          country_code: langOpt.cc,
          category: simCategoryFilter,
        }),
      });
      setSimHits(res.retrieved_hits || []);
      setSimTraces(res.tool_traces || []);
      setSimMode(res.retrieval_mode || '');
      setSimDuration(res.duration_ms || 0);

      const dec = res.decision;
      if (dec.need_human || !dec.should_reply) {
        const outTurn: SimChatTurn = {
          id: userTurnId + 1,
          direction: 'out',
          content: dec.need_human
            ? `[已触发转人工] ${dec.handoff_reason || '超出自主答复范围，通知业务员介入'}`
            : '[AI 判断暂无需回复]',
          zhTranslation: dec.zh_translation,
          needHuman: dec.need_human,
          handoffReason: dec.handoff_reason,
          shieldBlocked: res.shield_blocked,
          shieldReason: res.shield_reason,
          shieldToken: res.shield_token,
          isDemo: dec.is_demo,
        };
        setSimTurns((prev) => [...prev, outTurn]);
      } else {
        const segs =
          Array.isArray(dec.reply_segments) && dec.reply_segments.length > 0
            ? dec.reply_segments
            : [dec.reply_text || '[AI 判断暂无需回复]'];
        const zhSegs = Array.isArray(dec.zh_segments) ? dec.zh_segments : [];
        const total = segs.length;

        const buildBubbleTurn = (idx: number): SimChatTurn => {
          const zh =
            zhSegs[idx] ||
            (total <= 1 || idx === total - 1 ? dec.zh_translation : undefined);
          return {
            id: userTurnId + 1 + idx,
            direction: 'out',
            content: segs[idx],
            zhTranslation: zh,
            bubbleBadge: total > 1 ? `气泡 ${idx + 1}/${total}` : undefined,
            shieldBlocked: idx === total - 1 ? res.shield_blocked : false,
            shieldReason: idx === total - 1 ? res.shield_reason : undefined,
            shieldToken: idx === total - 1 ? res.shield_token : undefined,
            isDemo: idx === total - 1 ? dec.is_demo : false,
          };
        };

        setSimTurns((prev) => [...prev, buildBubbleTurn(0)]);
        for (let i = 1; i < total; i++) {
          const turnItem = buildBubbleTurn(i);
          const tid = window.setTimeout(() => {
            setSimTurns((prev) => [...prev, turnItem]);
          }, i * 320);
          simTimersRef.current.push(tid);
        }
      }
    } catch (err: any) {
      toast.error(err.message || '模拟问答执行失败');
    } finally {
      setSimRunning(false);
    }
  };

  const handleSavePolicy = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!aiConfig) return;
    setSavingPolicy(true);
    try {
      const res = await apiFetch<{
        ai_config: AIConfig;
        default_auto_reply_system_prompt?: string;
      }>('/api/v1/ai/config', {
        method: 'PUT',
        body: JSON.stringify({
          ...aiConfig,
          debounce_seconds: Math.max(0, Math.min(30, Number(aiConfig.debounce_seconds) || 0)),
          max_reply_bubbles: Math.max(1, Math.min(4, Number(aiConfig.max_reply_bubbles) || 3)),
          inter_bubble_delay_ms: Math.max(
            0,
            Math.min(8000, Number(aiConfig.inter_bubble_delay_ms ?? 1200) || 0)
          ),
          knowledge_top_k: Math.max(1, Math.min(12, Number(aiConfig.knowledge_top_k) || 5)),
          knowledge_min_score: Math.max(
            0.05,
            Math.min(0.85, Number(aiConfig.knowledge_min_score) || 0.25)
          ),
        }),
      });
      setAiConfig(res.ai_config);
      toast.success('智能客服策略与多语言向量配置已保存');
      await loadOverview();
    } catch (err: any) {
      toast.error(err.message || '保存失败');
    } finally {
      setSavingPolicy(false);
    }
  };

  const handleTestEmbedding = async () => {
    if (!aiConfig) return;
    setTestingEmbed(true);
    setEmbedTestRes(null);
    try {
      const res = await apiFetch<{ ok: boolean; message: string }>(
        '/api/v1/knowledge/embedding/test',
        {
          method: 'POST',
          body: JSON.stringify({
            base_url: aiConfig.embedding_base_url?.trim() || aiConfig.base_url,
            api_key: aiConfig.embedding_api_key?.trim() || '',
            model: aiConfig.embedding_model?.trim() || 'BAAI/bge-m3',
          }),
        }
      );
      setEmbedTestRes({ ok: true, message: res.message });
      toast.success(res.message);
    } catch (err: any) {
      const msg = err.message || '向量接口测试失败';
      setEmbedTestRes({ ok: false, message: msg });
      toast.error(msg);
    } finally {
      setTestingEmbed(false);
    }
  };

  const renderPromptPreview = () => {
    if (!aiConfig) return '';
    const replacements: Record<string, string> = {
      '{{company_name}}': companyName || 'Our Company',
      '{{persona}}': aiConfig.company_persona || '专业外贸业务顾问',
      '{{knowledge_base}}':
        '[运行时自动注入 Top-K 知识库检索命中片段 + 全局补充说明]',
      '{{handoff_rules}}': aiConfig.handoff_rules || '要求底价或人工介入时转人工',
      '{{target_lang}}': 'English',
    };
    const tpl = aiConfig.auto_reply_system_prompt?.trim() || defaultPrompt;
    let rendered = tpl.replace(
      /\{\{(company_name|persona|knowledge_base|handoff_rules|target_lang)\}\}/g,
      (m) => replacements[m] ?? m
    );
    if ((aiConfig.human_like_reply ?? true) && !rendered.includes('"reply_segments"')) {
      const mb = Math.max(1, Math.min(4, Number(aiConfig.max_reply_bubbles) || 3));
      rendered += `\n\n【真人即时聊天与拆气泡表达约束】\n1. 像真人在 WhatsApp 手机端聊天：使用地道口语短句，总篇幅控制在 1~3 句；若客户提问宽泛，先答核心规则再顺势追问 1 个关键问题，严禁一次罗列整张目录/价格表，严禁使用 **、#、1) 2) 3) 或 - 列表排版符号。\n2. 如回复包含“核心结论 + 补充或追问”，请拆为 2~${mb} 条独立短气泡放入 "reply_segments" 数组（并在 "zh_segments" 提供对应简体中文译文），简单 1 句话答复只放 1 条。`;
    }
    return rendered;
  };

  const renderEmbedBadge = (it: KnowledgeItem) => {
    switch (it.embed_status) {
      case 'ready':
        return (
          <Badge variant="emerald" dot>
            向量就绪
          </Badge>
        );
      case 'pending':
        return (
          <Badge variant="amber" dot>
            待向量化
          </Badge>
        );
      case 'failed':
        return (
          <Badge variant="rose" dot>
            向量失败
          </Badge>
        );
      default:
        return <Badge variant="neutral">词法索引</Badge>;
    }
  };

  return (
    <div className="flex-1 flex flex-col h-full overflow-hidden bg-[#F8FAFC] dark:bg-[#0D121D]">
      {/* 顶栏 */}
      <div className="h-[60px] px-7 border-b border-[#E2E8F0] dark:border-[#222B3C] bg-white dark:bg-[#121826] flex items-center justify-between gap-4 shrink-0">
        <div className="flex items-center gap-3 min-w-0">
          <div className="w-8 h-8 rounded-xl bg-blue-50 dark:bg-blue-950/60 text-[#2563EB] dark:text-[#60A5FA] flex items-center justify-center shrink-0">
            <Sparkles className="w-4 h-4" />
          </div>
          <div className="min-w-0">
            <h1 className="text-[15.5px] font-semibold text-[#0F172A] dark:text-white truncate">
              AI 智能客服与多语言知识库
            </h1>
          </div>
          {overview?.embedding_ready ? (
            <Badge variant="emerald" dot>
              多语言向量 · {overview.embedding_model}
            </Badge>
          ) : (
            <Badge variant="neutral">混合词法 / SKU 检索</Badge>
          )}
        </div>

        <SegmentedTabs
          size="sm"
          value={subTab}
          onChange={setSubTab}
          options={[
            { value: 'kb', label: '企业知识库', count: overview?.stats.total_items },
            { value: 'playground', label: '模拟问答测试' },
            { value: 'policy', label: '客服策略与向量模型' },
            { value: 'logs', label: '运行审计日志' },
          ]}
        />
      </div>

      {/* Tab 1: 企业知识库 */}
      {subTab === 'kb' && (
        <div className="flex-1 flex flex-col overflow-hidden p-5 gap-4 min-h-0">
          {/* 顶部概览与索引进度栏 */}
          <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-3.5 shrink-0">
            <StatCard
              label="知识条目总数"
              value={overview?.stats.total_items ?? 0}
              hint={`已启用 ${overview?.stats.enabled_items ?? 0} 条`}
              icon={<BookOpen className="w-4 h-4" />}
              tone="blue"
            />
            <StatCard
              label="知识分块 / 向量化"
              value={overview?.stats.total_chunks ?? 0}
              hint={`已向量就绪 ${overview?.stats.embedded_items ?? 0} 条`}
              icon={<Layers className="w-4 h-4" />}
              tone="emerald"
            />
            <StatCard
              label="累计客户问答命中"
              value={overview?.stats.total_hits ?? 0}
              hint="跨语种召回 + 工具补搜"
              icon={<Zap className="w-4 h-4" />}
              tone="amber"
            />
            <div className="ui-card p-4 flex flex-col justify-between gap-2">
              <div className="flex items-center justify-between gap-2">
                <span className="text-xs font-medium text-[#64748B] dark:text-[#94A3B8]">
                  多语言向量索引
                </span>
                {overview?.reindex?.running ? (
                  <Badge variant="blue" dot>
                    构建中 {overview.reindex.processed}/{overview.reindex.total}
                  </Badge>
                ) : overview?.embedding_ready ? (
                  <Badge variant="emerald">接口已配置</Badge>
                ) : (
                  <Badge variant="neutral">未配置向量</Badge>
                )}
              </div>
              {overview?.embedding_ready ? (
                <div className="flex items-center gap-2">
                  <button
                    type="button"
                    disabled={reindexing || overview?.reindex?.running}
                    onClick={() => handleTriggerReindex(false)}
                    className="ui-btn-secondary h-8 px-2.5 text-xs flex-1"
                  >
                    <RefreshCw
                      className={`w-3.5 h-3.5 ${
                        reindexing || overview?.reindex?.running ? 'animate-spin' : ''
                      }`}
                    />
                    <span>补齐索引</span>
                  </button>
                  <button
                    type="button"
                    disabled={reindexing || overview?.reindex?.running}
                    onClick={() => handleTriggerReindex(true)}
                    className="ui-btn-secondary h-8 px-2.5 text-xs"
                    title="按当前向量模型全量重新向量化所有启用条目"
                  >
                    全量重建
                  </button>
                </div>
              ) : (
                <button
                  type="button"
                  onClick={() => setSubTab('policy')}
                  className="ui-btn-secondary h-8 px-3 text-xs w-full justify-center text-[#2563EB]"
                >
                  <Cpu className="w-3.5 h-3.5" />
                  <span>去配置 BGE-M3 / Embedding</span>
                </button>
              )}
            </div>
          </div>

          {/* 主工作区：左侧分类树 + 右侧条目列表 */}
          <div className="flex-1 flex gap-4 min-h-0 overflow-hidden">
            {/* 左侧分类目录 */}
            <div className="w-60 shrink-0 ui-card flex flex-col overflow-hidden">
              <div className="px-4 py-3 border-b border-[#E2E8F0] dark:border-[#222B3C] flex items-center justify-between">
                <span className="text-xs font-semibold text-[#0F172A] dark:text-white">
                  知识分类目录
                </span>
                <button
                  type="button"
                  onClick={() => {
                    setEditingCat(null);
                    setCatName('');
                    setCatColor('blue');
                    setCatModalOpen(true);
                  }}
                  className="p-1 rounded-md text-[#2563EB] hover:bg-blue-50 dark:hover:bg-blue-950/50 transition-colors"
                  title="新建分类"
                >
                  <FolderPlus className="w-4 h-4" />
                </button>
              </div>

              <div className="flex-1 overflow-y-auto p-2 space-y-1">
                <button
                  type="button"
                  onClick={() => setSelectedCategory('all')}
                  className={`w-full px-3 py-2 rounded-lg text-xs flex items-center justify-between transition-colors ${
                    selectedCategory === 'all'
                      ? 'bg-[#EFF6FF] dark:bg-[#1E3A8A]/35 text-[#2563EB] dark:text-[#93C5FD] font-semibold'
                      : 'text-[#475569] dark:text-[#94A3B8] hover:bg-[#F1F5F9] dark:hover:bg-[#192234]'
                  }`}
                >
                  <span>全部知识条目</span>
                  <span className="font-mono text-[11px]">{overview?.stats.total_items ?? 0}</span>
                </button>

                {categories.map((cat) => {
                  const active = selectedCategory === cat.name;
                  return (
                    <div
                      key={cat.id || cat.name}
                      className={`group flex items-center justify-between rounded-lg px-2.5 py-1.5 text-xs transition-colors ${
                        active
                          ? 'bg-[#EFF6FF] dark:bg-[#1E3A8A]/35 text-[#2563EB] dark:text-[#93C5FD] font-semibold'
                          : 'text-[#475569] dark:text-[#94A3B8] hover:bg-[#F1F5F9] dark:hover:bg-[#192234]'
                      }`}
                    >
                      <button
                        type="button"
                        onClick={() => setSelectedCategory(cat.name)}
                        className="flex-1 text-left truncate py-0.5"
                      >
                        {cat.name}
                      </button>
                      <div className="flex items-center gap-1 shrink-0">
                        {cat.id > 0 && (
                          <div className="hidden group-hover:flex items-center gap-0.5">
                            <button
                              type="button"
                              onClick={() => {
                                setEditingCat(cat);
                                setCatName(cat.name);
                                setCatColor(cat.color || 'blue');
                                setCatModalOpen(true);
                              }}
                              className="p-1 rounded hover:bg-white/80 dark:hover:bg-[#0D121D] text-[#64748B] hover:text-[#2563EB]"
                              title="重命名分类"
                            >
                              <Pencil className="w-3 h-3" />
                            </button>
                            {cat.name !== '默认分类' && (
                              <button
                                type="button"
                                onClick={() => handleDeleteCategory(cat)}
                                className="p-1 rounded hover:bg-white/80 dark:hover:bg-[#0D121D] text-[#64748B] hover:text-rose-600"
                                title="删除分类（条目归入默认分类）"
                              >
                                <Trash2 className="w-3 h-3" />
                              </button>
                            )}
                          </div>
                        )}
                        <span className="font-mono text-[11px] px-1">{cat.item_count ?? 0}</span>
                      </div>
                    </div>
                  );
                })}
              </div>
            </div>

            {/* 右侧知识列表 */}
            <div className="flex-1 ui-card flex flex-col overflow-hidden min-w-0">
              {/* 工具栏 */}
              <div className="px-4 py-3 border-b border-[#E2E8F0] dark:border-[#222B3C] flex items-center justify-between gap-3 flex-wrap">
                <div className="flex items-center gap-2 flex-wrap flex-1 min-w-[260px]">
                  <div className="relative flex-1 min-w-[180px] max-w-xs">
                    <Search className="w-3.5 h-3.5 text-[#94A3B8] absolute left-3 top-1/2 -translate-y-1/2" />
                    <input
                      type="text"
                      value={searchQuery}
                      onChange={(e) => setSearchQuery(e.target.value)}
                      onKeyDown={(e) => {
                        if (e.key === 'Enter') loadItems();
                      }}
                      placeholder="搜索标题、关键词或答案..."
                      className="w-full h-8 pl-8 pr-3 text-xs ui-input"
                    />
                  </div>
                  <div className="w-28">
                    <SelectField
                      compact
                      value={filterType}
                      onChange={(e) => setFilterType(e.target.value)}
                    >
                      <option value="all">全部类型</option>
                      <option value="faq">FAQ 问答</option>
                      <option value="article">知识文章</option>
                    </SelectField>
                  </div>
                  <div className="w-28">
                    <SelectField
                      compact
                      value={filterEmbed}
                      onChange={(e) => setFilterEmbed(e.target.value)}
                    >
                      <option value="all">全部索引</option>
                      <option value="ready">向量就绪</option>
                      <option value="pending">待向量化</option>
                      <option value="failed">向量失败</option>
                      <option value="none">仅词法</option>
                    </SelectField>
                  </div>
                  <button
                    type="button"
                    onClick={loadItems}
                    className="ui-btn-secondary h-8 px-2.5 text-xs"
                  >
                    <RefreshCw className={`w-3.5 h-3.5 ${loadingKB ? 'animate-spin' : ''}`} />
                  </button>
                </div>

                <div className="flex items-center gap-2">
                  {selectedIds.length > 0 && (
                    <button
                      type="button"
                      onClick={handleBatchDelete}
                      className="ui-btn-secondary h-8 px-2.5 text-xs text-rose-600 border-rose-200 hover:bg-rose-50 dark:border-rose-900/60"
                    >
                      <Trash2 className="w-3.5 h-3.5" />
                      <span>删除选中 ({selectedIds.length})</span>
                    </button>
                  )}
                  <button
                    type="button"
                    onClick={() => {
                      setImportDefaultCat(
                        selectedCategory !== 'all' ? selectedCategory : defaultCatName
                      );
                      setImportModalOpen(true);
                    }}
                    className="ui-btn-secondary h-8 px-3 text-xs"
                  >
                    <Upload className="w-3.5 h-3.5" />
                    <span>批量导入</span>
                  </button>
                  <button
                    type="button"
                    onClick={openCreateItem}
                    className="ui-btn-primary h-8 px-3 text-xs"
                  >
                    <Plus className="w-3.5 h-3.5" />
                    <span>新增知识</span>
                  </button>
                </div>
              </div>

              {/* 列表区 */}
              <div className="flex-1 overflow-y-auto divide-y divide-[#E2E8F0] dark:divide-[#222B3C]">
                {items.length === 0 ? (
                  <div className="h-full flex flex-col items-center justify-center p-10 text-center space-y-3">
                    <div className="w-12 h-12 rounded-2xl bg-blue-50 dark:bg-blue-950/50 text-[#2563EB] flex items-center justify-center">
                      <BookOpen className="w-6 h-6" />
                    </div>
                    <div className="space-y-1 max-w-sm">
                      <div className="text-sm font-semibold text-[#0F172A] dark:text-white">
                        当前分类暂无知识内容
                      </div>
                      <p className="text-xs text-[#64748B] dark:text-[#94A3B8]">
                        录入产品型号、MOQ 起订量、交期、售后质保 FAQ 或批量导入文档后，AI 智能客服将自动按多语言语义精准检索回答客户。
                      </p>
                    </div>
                    <div className="flex items-center gap-2">
                      <button
                        type="button"
                        onClick={openCreateItem}
                        className="ui-btn-primary h-8 px-3.5 text-xs"
                      >
                        <Plus className="w-3.5 h-3.5" />
                        <span>立即新增首条知识</span>
                      </button>
                      <button
                        type="button"
                        onClick={() => setImportModalOpen(true)}
                        className="ui-btn-secondary h-8 px-3.5 text-xs"
                      >
                        <Upload className="w-3.5 h-3.5" />
                        <span>CSV / MD 批量导入</span>
                      </button>
                    </div>
                  </div>
                ) : (
                  items.map((it) => {
                    const checked = selectedIds.includes(it.id);
                    return (
                      <div
                        key={it.id}
                        className="px-4 py-3.5 hover:bg-[#F8FAFC]/80 dark:hover:bg-[#161F30]/60 transition-colors flex items-start gap-3"
                      >
                        <input
                          type="checkbox"
                          checked={checked}
                          onChange={(e) =>
                            setSelectedIds((prev) =>
                              e.target.checked
                                ? [...prev, it.id]
                                : prev.filter((id) => id !== it.id)
                            )
                          }
                          className="mt-1 rounded border-[#CBD5E1] text-[#2563EB]"
                        />

                        <div className="flex-1 min-w-0 space-y-1.5">
                          <div className="flex items-center justify-between gap-2 flex-wrap">
                            <div className="flex items-center gap-2 flex-wrap min-w-0">
                              <Badge variant={it.item_type === 'faq' ? 'blue' : 'violet'}>
                                {it.item_type === 'faq' ? 'FAQ 问答' : '知识文章'}
                              </Badge>
                              <Badge variant="neutral">{it.category}</Badge>
                              {renderEmbedBadge(it)}
                              <span className="text-[11px] font-mono text-[#64748B]">
                                {it.chunk_count} 分块 · 命中 {it.hit_count} 次
                              </span>
                            </div>

                            <div className="flex items-center gap-2 shrink-0">
                              <button
                                type="button"
                                onClick={() => openChunkInspector(it)}
                                className="inline-flex items-center gap-1 px-2 py-1 rounded-md text-[11px] font-medium text-[#475569] dark:text-[#CBD5E1] hover:bg-[#EEF2F6] dark:hover:bg-[#1E293B]"
                                title="查看分块切片明细"
                              >
                                <Layers className="w-3 h-3" />
                                <span>切片</span>
                              </button>
                              <button
                                type="button"
                                onClick={() => openEditItem(it)}
                                className="inline-flex items-center gap-1 px-2 py-1 rounded-md text-[11px] font-medium text-[#2563EB] hover:bg-blue-50 dark:hover:bg-blue-950/40"
                              >
                                <Pencil className="w-3 h-3" />
                                <span>编辑</span>
                              </button>
                              <button
                                type="button"
                                onClick={() => handleDeleteItem(it)}
                                className="p-1 rounded-md text-[#94A3B8] hover:text-rose-600 hover:bg-rose-50 dark:hover:bg-rose-950/40"
                                title="删除条目"
                              >
                                <Trash2 className="w-3.5 h-3.5" />
                              </button>
                              <Switch
                                checked={it.enabled}
                                onChange={(val) => handleToggleItem(it, val)}
                                label={`启用 ${it.title}`}
                              />
                            </div>
                          </div>

                          <div className="text-[13.5px] font-semibold text-[#0F172A] dark:text-white truncate">
                            {it.title}
                          </div>
                          <p className="text-xs text-[#475569] dark:text-[#94A3B8] line-clamp-2 leading-relaxed">
                            {it.content}
                          </p>

                          {(it.keywords || it.embed_error) && (
                            <div className="flex items-center gap-2 flex-wrap pt-0.5">
                              {it.keywords && (
                                <span className="text-[11px] text-[#64748B] font-mono">
                                  关键词: {it.keywords}
                                </span>
                              )}
                              {it.embed_error && (
                                <span className="text-[11px] text-rose-600 dark:text-rose-400">
                                  向量报错: {it.embed_error}
                                </span>
                              )}
                            </div>
                          )}
                        </div>
                      </div>
                    );
                  })
                )}
              </div>
            </div>
          </div>
        </div>
      )}

      {/* Tab 2: 模拟问答与命中测试 */}
      {subTab === 'playground' && (
        <div className="flex-1 flex gap-4 p-5 overflow-hidden min-h-0">
          {/* 左侧仿真聊天窗口 */}
          <div className="flex-1 ui-card flex flex-col overflow-hidden min-w-0">
            <div className="px-4 py-3 border-b border-[#E2E8F0] dark:border-[#222B3C] flex items-center justify-between gap-3 flex-wrap">
              <div className="flex items-center gap-2">
                <MessageSquareText className="w-4 h-4 text-[#2563EB]" />
                <span className="text-xs font-semibold text-[#0F172A] dark:text-white">
                  模拟海外买家多轮测试窗
                </span>
              </div>
              <div className="flex items-center gap-2 flex-wrap">
                <div className="w-40">
                  <SelectField
                    compact
                    value={simLangIdx}
                    onChange={(e) => setSimLangIdx(Number(e.target.value))}
                  >
                    {PLAYGROUND_LANG_OPTIONS.map((opt, idx) => (
                      <option key={opt.lang} value={idx}>
                        {opt.label}
                      </option>
                    ))}
                  </SelectField>
                </div>
                <div className="w-32">
                  <SelectField
                    compact
                    value={simCategoryFilter}
                    onChange={(e) => setSimCategoryFilter(e.target.value)}
                  >
                    <option value="">全部分类检索</option>
                    {categories.map((c) => (
                      <option key={c.name} value={c.name}>
                        限定：{c.name}
                      </option>
                    ))}
                  </SelectField>
                </div>
                <button
                  type="button"
                  onClick={() => {
                    clearSimTimers();
                    setSimTurns([]);
                    setSimHits([]);
                    setSimTraces([]);
                    setSimMode('');
                  }}
                  className="ui-btn-secondary h-8 px-2.5 text-xs"
                >
                  清空对话
                </button>
              </div>
            </div>

            <div className="flex-1 overflow-y-auto p-4 space-y-3 bg-[#F8FAFC]/70 dark:bg-[#0B0F19]/60">
              {simTurns.length === 0 ? (
                <div className="h-full flex flex-col items-center justify-center text-center p-6 space-y-4">
                  <div className="w-12 h-12 rounded-2xl bg-emerald-50 dark:bg-emerald-950/40 text-emerald-600 flex items-center justify-center">
                    <Bot className="w-6 h-6" />
                  </div>
                  <div className="space-y-1 max-w-md">
                    <div className="text-sm font-semibold text-[#0F172A] dark:text-white">
                      立即测试定制客服的知识检索与多语言回复效果
                    </div>
                    <p className="text-xs text-[#64748B] dark:text-[#94A3B8]">
                      模拟真实 WhatsApp 买家发送外语或中文提问，右侧将实时展示多语言向量相似度、关键词混合得分与 AI 工具二次搜索轨迹（不会向真实客户发送消息）。
                    </p>
                  </div>
                  <div className="flex flex-wrap justify-center gap-2 max-w-lg">
                    {SAMPLE_BUYER_QUERIES.map((sq) => (
                      <button
                        key={sq}
                        type="button"
                        onClick={() => handleRunPlayground(sq)}
                        className="px-3 py-1.5 rounded-lg text-xs bg-white dark:bg-[#121826] border border-[#E2E8F0] dark:border-[#222B3C] text-[#334155] dark:text-[#CBD5E1] hover:border-[#2563EB] hover:text-[#2563EB] transition-colors"
                      >
                        {sq}
                      </button>
                    ))}
                  </div>
                </div>
              ) : (
                simTurns.map((t) => (
                  <div
                    key={t.id}
                    className={`flex flex-col ${
                      t.direction === 'in' ? 'items-start' : 'items-end'
                    }`}
                  >
                    <div
                      className={`max-w-[82%] rounded-2xl px-3.5 py-2.5 text-[13px] leading-relaxed shadow-sm ${
                        t.direction === 'in'
                          ? 'bg-white dark:bg-[#161F30] text-[#0F172A] dark:text-[#F1F5F9] border border-[#E2E8F0] dark:border-[#243045]'
                          : t.needHuman
                          ? 'bg-amber-50 dark:bg-amber-950/40 text-amber-900 dark:text-amber-200 border border-amber-200 dark:border-amber-800'
                          : 'bg-[#2563EB] text-white'
                      }`}
                    >
                      <div className="whitespace-pre-wrap break-words">{t.content}</div>
                      {t.zhTranslation && !t.needHuman && (
                        <div className="mt-2 pt-1.5 border-t border-white/20 text-[11.5px] opacity-90">
                          中文译文：{t.zhTranslation}
                        </div>
                      )}
                      {t.shieldBlocked && (
                        <div className="mt-2 p-2 rounded-lg bg-rose-600 text-white text-[11px] flex items-center gap-1.5">
                          <ShieldAlert className="w-3.5 h-3.5 shrink-0" />
                          <span>
                            Sealo Shield 拦截提示：{t.shieldReason}（{t.shieldToken}）
                          </span>
                        </div>
                      )}
                      {(t.bubbleBadge || t.isDemo) && (
                        <div className="mt-1 flex items-center justify-end gap-2 text-[10px] opacity-75">
                          {t.bubbleBadge && <span>{t.bubbleBadge}</span>}
                          {t.isDemo && <span>免 Key 演示引擎回复</span>}
                        </div>
                      )}
                    </div>
                  </div>
                ))
              )}
            </div>

            <form
              onSubmit={(e) => {
                e.preventDefault();
                handleRunPlayground();
              }}
              className="p-3 border-t border-[#E2E8F0] dark:border-[#222B3C] bg-white dark:bg-[#121826] flex items-center gap-2"
            >
              <input
                type="text"
                value={simInput}
                onChange={(e) => setSimInput(e.target.value)}
                placeholder="输入模拟买家消息（支持英文/葡语/西语/中文）..."
                className="flex-1 ui-input h-9 text-xs"
              />
              <button
                type="submit"
                disabled={simRunning || !simInput.trim()}
                className="ui-btn-primary h-9 px-4 text-xs"
              >
                <Send className="w-3.5 h-3.5" />
                <span>{simRunning ? '检索推理中...' : '发送测试'}</span>
              </button>
            </form>
          </div>

          {/* 右侧 RAG 命中与轨迹诊断面板 */}
          <div className="w-[400px] shrink-0 ui-card flex flex-col overflow-hidden">
            <div className="px-4 py-3 border-b border-[#E2E8F0] dark:border-[#222B3C] flex items-center justify-between">
              <span className="text-xs font-semibold text-[#0F172A] dark:text-white">
                知识库命中与工具检索轨迹
              </span>
              {simMode && (
                <div className="flex items-center gap-1.5">
                  <Badge variant={simMode === 'hybrid' ? 'emerald' : 'blue'}>{simMode}</Badge>
                  <span className="font-mono text-[11px] text-[#64748B]">{simDuration}ms</span>
                </div>
              )}
            </div>

            <div className="flex-1 overflow-y-auto p-4 space-y-4">
              <div className="space-y-2">
                <div className="text-[11.5px] font-semibold text-[#334155] dark:text-[#CBD5E1]">
                  预召回命中条目 ({simHits.length})
                </div>
                {simHits.length === 0 ? (
                  <div className="p-4 rounded-xl bg-[#F8FAFC] dark:bg-[#0D121D] border border-dashed border-[#E2E8F0] dark:border-[#222B3C] text-xs text-[#64748B] text-center">
                    发送一条模拟买家消息，即可在此查看各知识条目的语义向量得分与词法匹配度。
                  </div>
                ) : (
                  simHits.map((h) => (
                    <div
                      key={h.item_id}
                      className="p-3 rounded-xl bg-[#F8FAFC] dark:bg-[#0D121D] border border-[#E2E8F0] dark:border-[#222B3C] space-y-1.5"
                    >
                      <div className="flex items-center justify-between gap-2">
                        <div className="flex items-center gap-1.5 min-w-0">
                          <Badge variant="blue">#{h.item_id}</Badge>
                          <Badge variant="neutral">{h.category}</Badge>
                        </div>
                        <span className="font-mono text-xs font-semibold text-emerald-600 dark:text-emerald-400">
                          {(h.final_score * 100).toFixed(1)}%
                        </span>
                      </div>
                      <div className="text-xs font-semibold text-[#0F172A] dark:text-white">
                        {h.title}
                      </div>
                      <div className="text-[11px] font-mono text-[#64748B] flex items-center gap-3">
                        <span>语义向量: {(h.vector_score * 100).toFixed(1)}%</span>
                        <span>词法/SKU: {(h.lexical_score * 100).toFixed(1)}%</span>
                      </div>
                      <div className="text-[11.5px] text-[#475569] dark:text-[#94A3B8] line-clamp-3 leading-relaxed pt-1 border-t border-[#E2E8F0]/70 dark:border-[#222B3C]">
                        {h.matched_chunk}
                      </div>
                    </div>
                  ))
                )}
              </div>

              {simTraces.length > 0 && (
                <div className="space-y-2 pt-2 border-t border-[#E2E8F0] dark:border-[#222B3C]">
                  <div className="text-[11.5px] font-semibold text-[#334155] dark:text-[#CBD5E1]">
                    Agent 执行与工具补搜轨迹 ({simTraces.length})
                  </div>
                  {simTraces.map((tr, idx) => (
                    <div
                      key={`${tr.tool}-${idx}`}
                      className="p-2.5 rounded-lg bg-[#F8FAFC] dark:bg-[#0B0F19] border border-[#E2E8F0] dark:border-[#222B3C] space-y-1 text-[11px] font-mono"
                    >
                      <div className="flex items-center justify-between">
                        <span className="font-semibold text-[#2563EB] dark:text-[#60A5FA]">
                          {tr.tool}
                        </span>
                        <span className="text-[#64748B]">{tr.duration_ms}ms</span>
                      </div>
                      {tr.args && (
                        <div className="text-[#475569] dark:text-[#94A3B8] break-all">
                          args: {tr.args}
                        </div>
                      )}
                      {tr.result_summary && (
                        <div className="text-[#334155] dark:text-[#CBD5E1] break-all line-clamp-3">
                          res: {tr.result_summary}
                        </div>
                      )}
                    </div>
                  ))}
                </div>
              )}
            </div>
          </div>
        </div>
      )}

      {/* Tab 3: 客服策略与向量模型 */}
      {subTab === 'policy' && aiConfig && (
        <div className="flex-1 overflow-y-auto p-6">
          <form onSubmit={handleSavePolicy} className="max-w-4xl mx-auto space-y-6">
            {/* 多语言向量模型配置 */}
            <div className="ui-card overflow-hidden">
              <div className="px-6 py-4 border-b border-[#E2E8F0] dark:border-[#222B3C] flex items-center justify-between gap-4">
                <div className="flex items-center gap-3">
                  <div className="w-9 h-9 rounded-xl bg-emerald-50 dark:bg-emerald-950/50 text-emerald-600 dark:text-emerald-400 flex items-center justify-center shrink-0">
                    <Cpu className="w-4 h-4" />
                  </div>
                  <div>
                    <h2 className="text-[14.5px] font-semibold text-[#0F172A] dark:text-white">
                      多语言向量检索引擎 (Multilingual Embedding RAG)
                    </h2>
                    <p className="text-xs text-[#64748B] dark:text-[#94A3B8]">
                      支持跨语种语义对齐（葡语/西语/英语买家提问直接命中中文知识库）；未启用时自动降级关键词与 SKU 检索。
                    </p>
                  </div>
                </div>
                <Switch
                  checked={Boolean(aiConfig.embedding_enabled)}
                  onChange={(v) => setAiConfig({ ...aiConfig, embedding_enabled: v })}
                  label="启用多语言向量检索"
                />
              </div>

              <div className="p-6 space-y-4">
                <div className="flex items-center gap-2 flex-wrap">
                  <span className="text-xs text-[#64748B] dark:text-[#94A3B8]">
                    快捷填入常用多语言模型：
                  </span>
                  {EMBED_PRESETS.map((p) => (
                    <button
                      key={p.label}
                      type="button"
                      onClick={() => {
                        setAiConfig({
                          ...aiConfig,
                          embedding_enabled: true,
                          embedding_base_url: p.baseUrl,
                          embedding_model: p.model,
                        });
                        setEmbedTestRes(null);
                      }}
                      className="px-2.5 py-1 rounded-lg text-[11.5px] font-medium bg-[#F1F5F9] dark:bg-[#161F30] text-[#334155] dark:text-[#CBD5E1] hover:bg-blue-50 hover:text-[#2563EB] dark:hover:bg-blue-950/50 transition-colors"
                    >
                      {p.label}
                    </button>
                  ))}
                </div>

                <div className="grid grid-cols-1 md:grid-cols-3 gap-4">
                  <div className="space-y-1.5">
                    <label className="block text-xs font-medium text-[#334155] dark:text-[#CBD5E1]">
                      Embedding Base URL
                    </label>
                    <input
                      type="text"
                      value={aiConfig.embedding_base_url || ''}
                      onChange={(e) =>
                        setAiConfig({ ...aiConfig, embedding_base_url: e.target.value })
                      }
                      placeholder={aiConfig.base_url || 'https://api.siliconflow.cn/v1'}
                      className="w-full ui-input font-mono text-xs"
                    />
                  </div>
                  <div className="space-y-1.5">
                    <label className="block text-xs font-medium text-[#334155] dark:text-[#CBD5E1]">
                      Embedding 模型名
                    </label>
                    <input
                      type="text"
                      value={aiConfig.embedding_model || ''}
                      onChange={(e) =>
                        setAiConfig({ ...aiConfig, embedding_model: e.target.value })
                      }
                      placeholder="BAAI/bge-m3"
                      className="w-full ui-input font-mono text-xs"
                    />
                  </div>
                  <div className="space-y-1.5">
                    <label className="block text-xs font-medium text-[#334155] dark:text-[#CBD5E1]">
                      Embedding API Key（选填）
                    </label>
                    <input
                      type="password"
                      value={aiConfig.embedding_api_key || ''}
                      onChange={(e) =>
                        setAiConfig({ ...aiConfig, embedding_api_key: e.target.value })
                      }
                      placeholder="本地 Ollama 可留空；同地址复用对话 Key"
                      className="w-full ui-input font-mono text-xs"
                    />
                  </div>
                </div>

                <div className="grid grid-cols-1 md:grid-cols-3 gap-4 items-end">
                  <div className="space-y-1.5">
                    <label className="block text-xs font-medium text-[#334155] dark:text-[#CBD5E1]">
                      每次最多召回条目数 (Top-K: 1~12)
                    </label>
                    <input
                      type="number"
                      min={1}
                      max={12}
                      value={aiConfig.knowledge_top_k ?? 5}
                      onChange={(e) =>
                        setAiConfig({ ...aiConfig, knowledge_top_k: Number(e.target.value) })
                      }
                      className="w-full ui-input font-mono text-xs"
                    />
                  </div>
                  <div className="space-y-1.5">
                    <label className="block text-xs font-medium text-[#334155] dark:text-[#CBD5E1]">
                      最低相似度阈值 (0.05~0.85)
                    </label>
                    <input
                      type="number"
                      step={0.05}
                      min={0.05}
                      max={0.85}
                      value={aiConfig.knowledge_min_score ?? 0.25}
                      onChange={(e) =>
                        setAiConfig({ ...aiConfig, knowledge_min_score: Number(e.target.value) })
                      }
                      className="w-full ui-input font-mono text-xs"
                    />
                  </div>
                  <div>
                    <button
                      type="button"
                      disabled={testingEmbed}
                      onClick={handleTestEmbedding}
                      className="ui-btn-secondary w-full h-10 text-xs justify-center"
                    >
                      <RefreshCw className={`w-3.5 h-3.5 ${testingEmbed ? 'animate-spin' : ''}`} />
                      <span>{testingEmbed ? '正在测试...' : '测试向量接口连通性'}</span>
                    </button>
                  </div>
                </div>

                {embedTestRes && (
                  <div
                    className={`p-3 rounded-xl border text-xs flex items-start gap-2 ${
                      embedTestRes.ok
                        ? 'bg-emerald-50/80 dark:bg-emerald-950/30 border-emerald-200 dark:border-emerald-900/60 text-emerald-800 dark:text-emerald-300'
                        : 'bg-rose-50/80 dark:bg-rose-950/30 border-rose-200 dark:border-rose-900/60 text-rose-800 dark:text-rose-300'
                    }`}
                  >
                    {embedTestRes.ok ? (
                      <CheckCircle2 className="w-4 h-4 shrink-0 mt-0.5 text-emerald-600" />
                    ) : (
                      <AlertTriangle className="w-4 h-4 shrink-0 mt-0.5 text-rose-600" />
                    )}
                    <span>{embedTestRes.message}</span>
                  </div>
                )}
              </div>
            </div>

            {/* 客服人设与托管策略 */}
            <div className="ui-card overflow-hidden">
              <div className="px-6 py-4 border-b border-[#E2E8F0] dark:border-[#222B3C] flex items-center justify-between gap-4">
                <div className="flex items-center gap-3">
                  <div className="w-9 h-9 rounded-xl bg-blue-50 dark:bg-blue-950/50 text-[#2563EB] flex items-center justify-center shrink-0">
                    <Sliders className="w-4 h-4" />
                  </div>
                  <div>
                    <h2 className="text-[14.5px] font-semibold text-[#0F172A] dark:text-white">
                      自动回复策略、客服人设与提示词模板
                    </h2>
                    <p className="text-xs text-[#64748B] dark:text-[#94A3B8]">
                      对外自动回复严格与内部 CRM 查数工具物理隔离，且发送前强制经过 Sealo Shield 风控检测
                    </p>
                  </div>
                </div>
                <Switch
                  checked={aiConfig.auto_reply_enabled}
                  onChange={(v) => setAiConfig({ ...aiConfig, auto_reply_enabled: v })}
                  label="启用客户 AI 自动回复"
                />
              </div>

              <div className="p-6 space-y-5">
                <div className="grid grid-cols-1 md:grid-cols-3 gap-3">
                  <div className="p-3 rounded-xl bg-[#F8FAFC] dark:bg-[#0D121D] border border-[#E2E8F0] dark:border-[#222B3C] flex items-center justify-between gap-3">
                    <div>
                      <div className="text-xs font-semibold text-[#0F172A] dark:text-white">
                        新进线默认开启托管
                      </div>
                      <div className="text-[11px] text-[#64748B] mt-0.5">
                        新客户首次进线自动接待
                      </div>
                    </div>
                    <Switch
                      checked={aiConfig.auto_enable_new_leads}
                      onChange={(v) => setAiConfig({ ...aiConfig, auto_enable_new_leads: v })}
                      label="新进线默认开启托管"
                    />
                  </div>
                  <div className="p-3 rounded-xl bg-[#F8FAFC] dark:bg-[#0D121D] border border-[#E2E8F0] dark:border-[#222B3C] flex items-center justify-between gap-3">
                    <div>
                      <div className="text-xs font-semibold text-[#0F172A] dark:text-white">
                        人工回复自动暂停
                      </div>
                      <div className="text-[11px] text-[#64748B] mt-0.5">
                        工作台/手机插话切回人工
                      </div>
                    </div>
                    <Switch
                      checked={aiConfig.auto_pause_on_human}
                      onChange={(v) => setAiConfig({ ...aiConfig, auto_pause_on_human: v })}
                      label="人工回复自动暂停"
                    />
                  </div>
                  <div className="p-3 rounded-xl bg-[#F8FAFC] dark:bg-[#0D121D] border border-[#E2E8F0] dark:border-[#222B3C] flex items-center justify-between gap-3">
                    <div>
                      <div className="text-xs font-semibold text-[#0F172A] dark:text-white">
                        连发防抖聚合（秒）
                      </div>
                      <div className="text-[11px] text-[#64748B] mt-0.5">
                        合并连续消息后统一作答
                      </div>
                    </div>
                    <input
                      type="number"
                      min={0}
                      max={30}
                      value={aiConfig.debounce_seconds}
                      onChange={(e) =>
                        setAiConfig({ ...aiConfig, debounce_seconds: Number(e.target.value) })
                      }
                      className="w-16 ui-input font-mono text-xs text-center"
                    />
                  </div>
                </div>

                <div className="grid grid-cols-1 md:grid-cols-3 gap-3">
                  <div className="p-3 rounded-xl bg-[#F8FAFC] dark:bg-[#0D121D] border border-[#E2E8F0] dark:border-[#222B3C] flex items-center justify-between gap-3">
                    <div>
                      <div className="text-xs font-semibold text-[#0F172A] dark:text-white">
                        拟人短句与渐进式沟通
                      </div>
                      <div className="text-[11px] text-[#64748B] mt-0.5">
                        口语短句、禁列表并拆气泡
                      </div>
                    </div>
                    <Switch
                      checked={aiConfig.human_like_reply ?? true}
                      onChange={(v) => setAiConfig({ ...aiConfig, human_like_reply: v })}
                      label="拟人短句与渐进式沟通"
                    />
                  </div>
                  <div className="p-3 rounded-xl bg-[#F8FAFC] dark:bg-[#0D121D] border border-[#E2E8F0] dark:border-[#222B3C] flex items-center justify-between gap-3">
                    <div>
                      <div className="text-xs font-semibold text-[#0F172A] dark:text-white">
                        单次最多气泡数
                      </div>
                      <div className="text-[11px] text-[#64748B] mt-0.5">
                        拆条上限，防刷屏也防长段落
                      </div>
                    </div>
                    <select
                      value={aiConfig.max_reply_bubbles ?? 3}
                      onChange={(e) =>
                        setAiConfig({ ...aiConfig, max_reply_bubbles: Number(e.target.value) })
                      }
                      disabled={!(aiConfig.human_like_reply ?? true)}
                      className="w-24 ui-input text-xs text-center"
                    >
                      <option value={1}>1 条</option>
                      <option value={2}>2 条</option>
                      <option value={3}>3 条（推荐）</option>
                      <option value={4}>4 条</option>
                    </select>
                  </div>
                  <div className="p-3 rounded-xl bg-[#F8FAFC] dark:bg-[#0D121D] border border-[#E2E8F0] dark:border-[#222B3C] flex items-center justify-between gap-3">
                    <div>
                      <div className="text-xs font-semibold text-[#0F172A] dark:text-white">
                        气泡停顿间隔 (ms)
                      </div>
                      <div className="text-[11px] text-[#64748B] mt-0.5">
                        拆多条气泡之间的打字节奏
                      </div>
                    </div>
                    <input
                      type="number"
                      min={0}
                      max={8000}
                      step={100}
                      value={aiConfig.inter_bubble_delay_ms ?? 1200}
                      onChange={(e) =>
                        setAiConfig({
                          ...aiConfig,
                          inter_bubble_delay_ms: Number(e.target.value),
                        })
                      }
                      disabled={!(aiConfig.human_like_reply ?? true)}
                      className="w-20 ui-input font-mono text-xs text-center"
                    />
                  </div>
                </div>

                <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
                  <div className="space-y-1.5">
                    <label className="block text-xs font-medium text-[#334155] dark:text-[#CBD5E1]">
                      对外客服人设与语气 (Persona)
                    </label>
                    <textarea
                      rows={3}
                      value={aiConfig.company_persona}
                      onChange={(e) =>
                        setAiConfig({ ...aiConfig, company_persona: e.target.value })
                      }
                      className="w-full ui-input text-xs leading-relaxed"
                    />
                  </div>
                  <div className="space-y-1.5">
                    <label className="block text-xs font-medium text-[#334155] dark:text-[#CBD5E1]">
                      自动转人工边界规则 (Handoff Rules)
                    </label>
                    <textarea
                      rows={3}
                      value={aiConfig.handoff_rules}
                      onChange={(e) => setAiConfig({ ...aiConfig, handoff_rules: e.target.value })}
                      className="w-full ui-input text-xs leading-relaxed"
                    />
                  </div>
                </div>

                <div className="space-y-1.5">
                  <label className="block text-xs font-medium text-[#334155] dark:text-[#CBD5E1]">
                    全局常驻基础补充说明（可选，每次对话都会随检索结果一并注入）
                  </label>
                  <textarea
                    rows={3}
                    value={aiConfig.knowledge_base}
                    onChange={(e) => setAiConfig({ ...aiConfig, knowledge_base: e.target.value })}
                    placeholder="可填写公司简介、统一工作时间、官网域名等全局固定信息；详细产品与问答建议在「企业知识库」页签按条目管理。"
                    className="w-full ui-input text-xs leading-relaxed"
                  />
                </div>

                <div className="space-y-2">
                  <div className="flex items-center justify-between gap-2">
                    <label className="block text-xs font-medium text-[#334155] dark:text-[#CBD5E1]">
                      系统提示词模板 (System Prompt)
                    </label>
                    <div className="flex items-center gap-2">
                      <button
                        type="button"
                        onClick={() => setPreviewPromptMode((v) => !v)}
                        className="ui-btn-secondary h-7 px-2.5 text-[11.5px]"
                      >
                        {previewPromptMode ? (
                          <>
                            <Pencil className="w-3 h-3" />
                            <span>返回编辑</span>
                          </>
                        ) : (
                          <>
                            <Eye className="w-3 h-3" />
                            <span>预览效果</span>
                          </>
                        )}
                      </button>
                      <button
                        type="button"
                        onClick={() => {
                          setAiConfig({ ...aiConfig, auto_reply_system_prompt: defaultPrompt });
                          setPreviewPromptMode(false);
                        }}
                        className="ui-btn-secondary h-7 px-2.5 text-[11.5px]"
                      >
                        <RotateCcw className="w-3 h-3" />
                        <span>恢复默认</span>
                      </button>
                    </div>
                  </div>
                  {previewPromptMode ? (
                    <pre className="w-full p-3 rounded-xl bg-[#F8FAFC] dark:bg-[#0B0F19] border border-[#E2E8F0] dark:border-[#222B3C] font-mono text-[11.5px] leading-relaxed whitespace-pre-wrap max-h-[260px] overflow-y-auto">
                      {renderPromptPreview()}
                    </pre>
                  ) : (
                    <textarea
                      ref={promptRef}
                      rows={9}
                      value={aiConfig.auto_reply_system_prompt || ''}
                      onChange={(e) =>
                        setAiConfig({ ...aiConfig, auto_reply_system_prompt: e.target.value })
                      }
                      className="w-full ui-input font-mono text-[11.5px] leading-relaxed"
                    />
                  )}
                </div>
              </div>

              <div className="px-6 py-4 bg-[#F8FAFC] dark:bg-[#0F1522] border-t border-[#E2E8F0] dark:border-[#222B3C] flex justify-end">
                <button type="submit" disabled={savingPolicy} className="ui-btn-primary">
                  <CheckCircle2 className="w-4 h-4" />
                  <span>{savingPolicy ? '正在保存...' : '保存智能客服策略与向量配置'}</span>
                </button>
              </div>
            </div>
          </form>
        </div>
      )}

      {/* Tab 4: 运行审计日志 */}
      {subTab === 'logs' && (
        <div className="flex-1 flex flex-col overflow-hidden p-5 gap-4">
          <div className="ui-card flex-1 flex flex-col overflow-hidden">
            <div className="px-5 py-3.5 border-b border-[#E2E8F0] dark:border-[#222B3C] flex items-center justify-between gap-3 flex-wrap">
              <div className="flex items-center gap-2">
                <ScrollText className="w-4 h-4 text-[#2563EB]" />
                <span className="text-xs font-semibold text-[#0F172A] dark:text-white">
                  AI 运行、知识召回与工具调用审计日志
                </span>
              </div>
              <div className="flex items-center gap-2.5 flex-wrap">
                <SegmentedTabs
                  size="sm"
                  value={logProfileFilter}
                  onChange={setLogProfileFilter}
                  options={[
                    { value: 'customer_auto_reply', label: '对外智能客服' },
                    { value: 'internal_copilot', label: '内部业务助理' },
                    { value: 'all', label: '全部记录' },
                  ]}
                />
                <button
                  type="button"
                  onClick={() => loadRuns(logProfileFilter)}
                  disabled={loadingRuns}
                  className="ui-btn-secondary h-8 px-2.5 text-xs"
                >
                  <RefreshCw className={`w-3.5 h-3.5 ${loadingRuns ? 'animate-spin' : ''}`} />
                  <span>刷新</span>
                </button>
              </div>
            </div>

            <div className="flex-1 overflow-y-auto divide-y divide-[#E2E8F0] dark:divide-[#222B3C]">
              {runs.length === 0 ? (
                <div className="p-10 text-center text-xs text-[#64748B]">暂无运行审计记录</div>
              ) : (
                runs.map((run) => {
                  const expanded = Boolean(expandedRunIds[run.id]);
                  return (
                    <div key={run.id} className="px-5 py-3.5 text-xs space-y-1.5">
                      <div className="flex items-center justify-between gap-2 flex-wrap">
                        <div className="flex items-center gap-2">
                          <Badge variant={run.profile === 'customer_auto_reply' ? 'emerald' : 'blue'}>
                            {run.profile === 'customer_auto_reply' ? '对外智能客服' : '内部 Copilot'}
                          </Badge>
                          <Badge
                            variant={
                              run.status === 'ok' || run.status === 'demo_fallback'
                                ? 'neutral'
                                : run.status === 'handoff' || run.status === 'draft_pending'
                                ? 'amber'
                                : 'rose'
                            }
                          >
                            {run.status}
                          </Badge>
                          <span className="font-mono text-[11px] text-[#64748B]">
                            {run.model_name} · {run.duration_ms}ms
                          </span>
                        </div>
                        <div className="flex items-center gap-2.5">
                          <span className="text-[11px] text-[#94A3B8]">
                            {new Date(run.created_at).toLocaleString()}
                          </span>
                          <button
                            type="button"
                            onClick={() =>
                              setExpandedRunIds((prev) => ({ ...prev, [run.id]: !prev[run.id] }))
                            }
                            className="inline-flex items-center gap-1 px-2 py-0.5 rounded-md text-[11px] font-medium bg-[#F1F5F9] dark:bg-[#161F30] text-[#334155] dark:text-[#CBD5E1]"
                          >
                            {expanded ? (
                              <>
                                <ChevronUp className="w-3 h-3" />
                                <span>收起</span>
                              </>
                            ) : (
                              <>
                                <ChevronDown className="w-3 h-3" />
                                <span>查看详情</span>
                              </>
                            )}
                          </button>
                        </div>
                      </div>
                      <div className="text-[#334155] dark:text-[#CBD5E1] truncate">
                        <span className="font-medium">输入：</span>
                        {run.input_summary}
                      </div>
                      <div className="text-[#64748B] dark:text-[#94A3B8] truncate">
                        <span className="font-medium">输出：</span>
                        {run.output_summary}
                      </div>

                      {expanded && (
                        <div className="mt-2 p-3 rounded-xl bg-[#F8FAFC] dark:bg-[#0B0F19] border border-[#E2E8F0] dark:border-[#222B3C] space-y-2.5">
                          {run.tool_calls_json && (
                            <div className="space-y-1">
                              <span className="text-[11px] font-semibold">
                                知识检索与工具调用轨迹
                              </span>
                              <pre className="p-2 rounded-lg bg-white dark:bg-[#121826] border border-[#E2E8F0] dark:border-[#222B3C] font-mono text-[11px] whitespace-pre-wrap break-words max-h-48 overflow-y-auto">
                                {run.tool_calls_json}
                              </pre>
                            </div>
                          )}
                          {run.system_prompt && (
                            <div className="space-y-1">
                              <div className="flex items-center justify-between">
                                <span className="text-[11px] font-semibold">System Prompt</span>
                                <button
                                  type="button"
                                  onClick={() => {
                                    navigator.clipboard?.writeText(run.system_prompt || '');
                                    toast.success('已复制 System Prompt');
                                  }}
                                  className="inline-flex items-center gap-1 text-[11px] text-[#2563EB]"
                                >
                                  <Copy className="w-3 h-3" />
                                  <span>复制</span>
                                </button>
                              </div>
                              <pre className="p-2 rounded-lg bg-white dark:bg-[#121826] border border-[#E2E8F0] dark:border-[#222B3C] font-mono text-[11px] whitespace-pre-wrap break-words max-h-56 overflow-y-auto">
                                {run.system_prompt}
                              </pre>
                            </div>
                          )}
                        </div>
                      )}
                    </div>
                  );
                })
              )}
            </div>
          </div>
        </div>
      )}

      {/* 弹窗 1：新增 / 编辑知识条目 */}
      <Modal
        open={itemModalOpen}
        onClose={() => !savingItem && setItemModalOpen(false)}
        title={editingItem ? '编辑知识内容' : '新增知识内容'}
        subtitle="支持 FAQ 标准问答与长篇产品/政策文档（保存时自动完成智能切片与多语言向量索引）"
        maxWidth="max-w-2xl"
      >
        <form onSubmit={handleSaveItem} className="space-y-4">
          <div className="flex items-center justify-between gap-4 flex-wrap">
            <SegmentedTabs
              size="sm"
              value={itemType}
              onChange={setItemType}
              options={[
                { value: 'faq', label: 'FAQ 问答对' },
                { value: 'article', label: '知识文章 / 产品规格' },
              ]}
            />
            <div className="flex items-center gap-2">
              <span className="text-xs text-[#64748B]">立即启用</span>
              <Switch checked={itemEnabled} onChange={setItemEnabled} label="启用知识" />
            </div>
          </div>

          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3.5">
            <div className="space-y-1.5">
              <label className="block text-xs font-medium text-[#334155] dark:text-[#CBD5E1]">
                所属分类
              </label>
              <SelectField
                value={itemCategory}
                onChange={(e) => setItemCategory(e.target.value)}
              >
                {categories.map((c) => (
                  <option key={c.name} value={c.name}>
                    {c.name}
                  </option>
                ))}
                {!categories.some((c) => c.name === itemCategory) && (
                  <option value={itemCategory}>{itemCategory}</option>
                )}
              </SelectField>
            </div>
            <div className="space-y-1.5">
              <label className="block text-xs font-medium text-[#334155] dark:text-[#CBD5E1]">
                关键词 / SKU 型号（逗号分隔）
              </label>
              <input
                type="text"
                value={itemKeywords}
                onChange={(e) => setItemKeywords(e.target.value)}
                placeholder="如：X200, MOQ, CE, 起订量"
                className="w-full ui-input text-xs"
              />
            </div>
          </div>

          <div className="space-y-1.5">
            <label className="block text-xs font-medium text-[#334155] dark:text-[#CBD5E1]">
              {itemType === 'faq' ? '标准问题 *' : '知识标题 *'}
            </label>
            <input
              type="text"
              required
              value={itemTitle}
              onChange={(e) => setItemTitle(e.target.value)}
              placeholder={
                itemType === 'faq'
                  ? '例如：X200 型号的最小起订量（MOQ）和常规交期是多少？'
                  : '例如：X200 Pro 产品参数规格与包装运输手册'
              }
              className="w-full ui-input text-xs"
            />
          </div>

          {itemType === 'faq' && (
            <div className="space-y-1.5">
              <label className="block text-xs font-medium text-[#334155] dark:text-[#CBD5E1]">
                多语言相似问法 / 别名（选填，每行一条）
              </label>
              <textarea
                rows={2}
                value={itemAliases}
                onChange={(e) => setItemAliases(e.target.value)}
                placeholder="例如：What is the minimum order quantity for X200?&#10;Qual é o MOQ do X200?"
                className="w-full ui-input text-xs"
              />
            </div>
          )}

          <div className="space-y-1.5">
            <label className="block text-xs font-medium text-[#334155] dark:text-[#CBD5E1]">
              {itemType === 'faq' ? '标准回复口径 / 答案正文 *' : '文档正文（支持 Markdown # / ## 章节） *'}
            </label>
            <textarea
              rows={7}
              required
              value={itemContent}
              onChange={(e) => setItemContent(e.target.value)}
              placeholder="录入精确的产品参数、报价区间、贸易条款、认证或售后规则，AI 回复客户时将严格依据此处内容。"
              className="w-full ui-input text-xs leading-relaxed"
            />
          </div>

          <div className="flex items-center justify-end gap-2.5 pt-1">
            <button
              type="button"
              disabled={savingItem}
              onClick={() => setItemModalOpen(false)}
              className="ui-btn-secondary"
            >
              取消
            </button>
            <button type="submit" disabled={savingItem} className="ui-btn-primary">
              <span>{savingItem ? '正在切片与索引...' : '保存并构建索引'}</span>
            </button>
          </div>
        </form>
      </Modal>

      {/* 弹窗 2：批量导入 CSV / MD / TXT */}
      <Modal
        open={importModalOpen}
        onClose={() => !importing && setImportModalOpen(false)}
        title="批量导入企业知识"
        subtitle="支持上传 .csv / .md / .txt 文件或直接粘贴结构化内容（长文档将自动按章节切片）"
        maxWidth="max-w-xl"
      >
        <form onSubmit={handleImportSubmit} className="space-y-4">
          <div className="flex items-center justify-between gap-3 flex-wrap">
            <SegmentedTabs
              size="sm"
              value={importMode}
              onChange={setImportMode}
              options={[
                { value: 'file', label: '上传文件 (.csv / .md / .txt)' },
                { value: 'paste', label: '粘贴文本导入' },
              ]}
            />
            <div className="flex items-center gap-2">
              <button
                type="button"
                onClick={() => downloadImportTemplate('csv')}
                className="inline-flex items-center gap-1 text-xs text-[#2563EB] hover:underline"
              >
                <Download className="w-3.5 h-3.5" />
                <span>CSV 模板</span>
              </button>
              <button
                type="button"
                onClick={() => downloadImportTemplate('md')}
                className="inline-flex items-center gap-1 text-xs text-[#2563EB] hover:underline"
              >
                <Download className="w-3.5 h-3.5" />
                <span>MD 模板</span>
              </button>
            </div>
          </div>

          <div className="space-y-1.5">
            <label className="block text-xs font-medium text-[#334155] dark:text-[#CBD5E1]">
              默认归入分类（未在文件中指定分类时生效）
            </label>
            <SelectField
              value={importDefaultCat}
              onChange={(e) => setImportDefaultCat(e.target.value)}
            >
              {categories.map((c) => (
                <option key={c.name} value={c.name}>
                  {c.name}
                </option>
              ))}
            </SelectField>
          </div>

          {importMode === 'file' ? (
            <div className="space-y-1.5">
              <label className="block text-xs font-medium text-[#334155] dark:text-[#CBD5E1]">
                选择知识文件（最大 5MB）
              </label>
              <input
                type="file"
                accept=".csv,.md,.markdown,.txt"
                onChange={(e) => setImportFile(e.target.files?.[0] || null)}
                className="block w-full text-xs text-[#475569] file:mr-3 file:py-2 file:px-3.5 file:rounded-lg file:border-0 file:text-xs file:font-semibold file:bg-[#EFF6FF] file:text-[#2563EB] hover:file:bg-blue-100"
              />
            </div>
          ) : (
            <div className="space-y-2.5">
              <div className="w-48">
                <SelectField
                  compact
                  value={importPasteFormat}
                  onChange={(e) => setImportPasteFormat(e.target.value as any)}
                >
                  <option value="paste.md">Markdown / Q&A 格式</option>
                  <option value="paste.csv">CSV 表格格式</option>
                  <option value="paste.txt">纯文本文章</option>
                </SelectField>
              </div>
              <textarea
                rows={7}
                value={importPasteText}
                onChange={(e) => setImportPasteText(e.target.value)}
                placeholder={`支持 Q:/A: 问答块或 Markdown 标题分段，例如：\nQ: 你们的保修期是多久？\nA: 所有主机提供 12 个月质量保修。`}
                className="w-full ui-input font-mono text-xs leading-relaxed"
              />
            </div>
          )}

          <div className="flex items-center justify-end gap-2.5">
            <button
              type="button"
              disabled={importing}
              onClick={() => setImportModalOpen(false)}
              className="ui-btn-secondary"
            >
              取消
            </button>
            <button type="submit" disabled={importing} className="ui-btn-primary">
              <Upload className="w-3.5 h-3.5" />
              <span>{importing ? '正在解析入库...' : '开始导入'}</span>
            </button>
          </div>
        </form>
      </Modal>

      {/* 弹窗 3：分类新增 / 重命名 */}
      <Modal
        open={catModalOpen}
        onClose={() => !savingCat && setCatModalOpen(false)}
        title={editingCat ? '编辑知识分类' : '新增知识分类'}
        maxWidth="max-w-sm"
      >
        <form onSubmit={handleSaveCategory} className="space-y-4">
          <div className="space-y-1.5">
            <label className="block text-xs font-medium text-[#334155] dark:text-[#CBD5E1]">
              分类名称
            </label>
            <input
              type="text"
              required
              value={catName}
              onChange={(e) => setCatName(e.target.value)}
              placeholder="如：认证资质 / 支付条款"
              className="w-full ui-input text-xs"
            />
          </div>
          <div className="flex items-center justify-end gap-2">
            <button
              type="button"
              disabled={savingCat}
              onClick={() => setCatModalOpen(false)}
              className="ui-btn-secondary"
            >
              取消
            </button>
            <button type="submit" disabled={savingCat} className="ui-btn-primary">
              <span>{savingCat ? '保存中...' : '保存分类'}</span>
            </button>
          </div>
        </form>
      </Modal>

      {/* 弹窗 4：切片明细查看 */}
      <Modal
        open={chunkModalOpen}
        onClose={() => setChunkModalOpen(false)}
        title={inspectingItem ? `分块切片明细 · ${inspectingItem.title}` : '分块切片明细'}
        subtitle="系统在保存知识时会自动注入分类、标题与关键词上下文头，确保跨段落检索不丢失主体语义"
        maxWidth="max-w-2xl"
      >
        <div className="space-y-3 max-h-[60vh] overflow-y-auto">
          {loadingChunks ? (
            <div className="p-6 text-center text-xs text-[#64748B]">加载切片数据中...</div>
          ) : inspectingChunks.length === 0 ? (
            <div className="p-6 text-center text-xs text-[#64748B]">暂无分块数据</div>
          ) : (
            inspectingChunks.map((ch) => (
              <div
                key={ch.id}
                className="p-3 rounded-xl bg-[#F8FAFC] dark:bg-[#0D121D] border border-[#E2E8F0] dark:border-[#222B3C] space-y-1.5"
              >
                <div className="flex items-center justify-between text-[11px] font-mono text-[#64748B]">
                  <span>
                    Chunk #{ch.chunk_index} · 约 {ch.token_estimate} tokens
                  </span>
                  {ch.embedding_dim > 0 ? (
                    <Badge variant="emerald">
                      {ch.embed_model} · {ch.embedding_dim}维
                    </Badge>
                  ) : (
                    <Badge variant="neutral">仅词法</Badge>
                  )}
                </div>
                <pre className="text-xs font-sans text-[#0F172A] dark:text-[#E2E8F0] whitespace-pre-wrap break-words leading-relaxed">
                  {ch.chunk_text}
                </pre>
              </div>
            ))
          )}
        </div>
      </Modal>
    </div>
  );
};
