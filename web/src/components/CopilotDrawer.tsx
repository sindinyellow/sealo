import React, { useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import {
  Bot,
  Send,
  X,
  Trash2,
  Loader2,
  Check,
  Ban,
  Wrench,
  Sparkles,
  ArrowUpRight,
  ShieldCheck,
  Copy,
  CornerUpLeft,
  AlertTriangle,
  BookOpen,
  ChevronDown,
  ChevronUp,
  UserCheck,
} from 'lucide-react';
import {
  AICopilotMessage,
  AIPendingDraft,
  apiFetch,
  ToolTrace,
} from '../lib/api';
import { useAppStore } from '../stores/appStore';
import { CopilotMarkdown, stripMarkdownPlain } from './CopilotMarkdown';
import { Badge } from './ui/Primitives';
import { toast } from './ui/Toast';

const TOOL_LABELS: Record<string, string> = {
  search_contacts: '检索客户库',
  get_contact_timeline: '读取双语会话',
  get_workspace_summary: '统计经营概览',
  list_risk_alerts: '核查风控告警',
  prepare_or_send_reply: '拟定/代发回复',
  set_contact_ai_takeover: '切换 AI 托管',
  search_knowledge: '检索企业知识库',
  get_knowledge_item: '读取知识全文',
};

function parseToolTraces(raw?: string): ToolTrace[] {
  if (!raw) return [];
  try {
    const parsed = JSON.parse(raw);
    return Array.isArray(parsed) ? parsed : [];
  } catch {
    return [];
  }
}

interface GroupedTrace {
  tool: string;
  label: string;
  items: ToolTrace[];
}

function groupToolTraces(traces: ToolTrace[]): GroupedTrace[] {
  const map = new Map<string, GroupedTrace>();
  for (const tr of traces) {
    const existing = map.get(tr.tool);
    if (existing) {
      existing.items.push(tr);
    } else {
      map.set(tr.tool, {
        tool: tr.tool,
        label: TOOL_LABELS[tr.tool] || tr.tool,
        items: [tr],
      });
    }
  }
  return Array.from(map.values());
}

function formatTraceArgsPreview(args?: string): string {
  if (!args) return '';
  try {
    const parsed = JSON.parse(args);
    if (parsed && typeof parsed === 'object') {
      if (typeof parsed.query === 'string' && parsed.query.trim()) {
        return `关键词: ${parsed.query}`;
      }
      if (typeof parsed.customer_name === 'string' && parsed.customer_name.trim()) {
        return `客户: ${parsed.customer_name}`;
      }
      if (typeof parsed.contact_id === 'number') {
        return `客户 #${parsed.contact_id}`;
      }
      if (typeof parsed.item_id === 'number') {
        return `知识条目 #${parsed.item_id}`;
      }
    }
  } catch {
    // ignore malformed json
  }
  return args;
}

export const CopilotDrawer: React.FC = () => {
  const {
    user,
    copilotOpen,
    setCopilotOpen,
    activeInboxContactId,
    activeInboxContext,
    pendingCopilotPrompt,
    clearPendingCopilotPrompt,
    fillInboxComposer,
    openContactInInbox,
  } = useAppStore();

  const [messages, setMessages] = useState<AICopilotMessage[]>([]);
  const [loading, setLoading] = useState(false);
  const [sending, setSending] = useState(false);
  const [actingDraftId, setActingDraftId] = useState<number | null>(null);
  const actingDraftIdRef = useRef<number | null>(null);
  const [expandedTraceMsgIds, setExpandedTraceMsgIds] = useState<Record<number, boolean>>({});
  const [input, setInput] = useState('');
  const listScrollRef = useRef<HTMLDivElement | null>(null);
  const pendingInitialSnapRef = useRef<boolean>(true);
  const openLoadDoneRef = useRef<boolean>(false);
  const prevTailKeyRef = useRef<string>('');
  const isNearBottomRef = useRef<boolean>(true);
  const forceScrollBottomRef = useRef<boolean>(false);
  const lastScrollTopRef = useRef<number>(0);
  const inputRef = useRef<HTMLTextAreaElement | null>(null);

  const handleListScroll = () => {
    const el = listScrollRef.current;
    if (!el) return;
    const distanceFromBottom = el.scrollHeight - el.scrollTop - el.clientHeight;
    if (distanceFromBottom <= 96) {
      isNearBottomRef.current = true;
    } else if (el.scrollTop < lastScrollTopRef.current - 2) {
      isNearBottomRef.current = false;
    }
    lastScrollTopRef.current = el.scrollTop;
  };

  const loadMessages = async () => {
    setLoading(true);
    try {
      const res = await apiFetch<{
        messages: AICopilotMessage[];
        pending_draft?: AIPendingDraft | null;
      }>('/api/v1/copilot/messages');
      setMessages(res.messages || []);
    } catch (err: any) {
      toast.error(err.message || '加载 AI 助理记录失败');
    } finally {
      openLoadDoneRef.current = true;
      setLoading(false);
    }
  };

  useEffect(() => {
    if (copilotOpen) {
      void loadMessages();
      const timer = window.setTimeout(() => {
        inputRef.current?.focus({ preventScroll: true });
      }, 60);
      return () => window.clearTimeout(timer);
    }
  }, [copilotOpen]);

  useLayoutEffect(() => {
    if (!copilotOpen) {
      pendingInitialSnapRef.current = true;
      openLoadDoneRef.current = false;
      prevTailKeyRef.current = '';
      isNearBottomRef.current = true;
      forceScrollBottomRef.current = false;
      lastScrollTopRef.current = 0;
      return;
    }

    const el = listScrollRef.current;
    if (!el) return;

    const lastMsg = messages[messages.length - 1];
    const tailKey = lastMsg
      ? `${lastMsg.id}:${messages.length}:${lastMsg.draft?.id ?? 0}:${lastMsg.draft?.status ?? ''}:${sending ? 1 : 0}`
      : `empty:${sending ? 1 : 0}`;

    // 首次打开或重新打开抽屉时，在首帧绘制前同步直接置底，避免从顶部一路下滑
    if (pendingInitialSnapRef.current) {
      const hasPersistedMessages = Boolean(lastMsg && lastMsg.id > 0);
      if (!hasPersistedMessages && !openLoadDoneRef.current) {
        el.scrollTop = el.scrollHeight;
        lastScrollTopRef.current = el.scrollTop;
        return;
      }
      el.scrollTop = el.scrollHeight;
      lastScrollTopRef.current = el.scrollTop;
      isNearBottomRef.current = true;
      forceScrollBottomRef.current = false;
      prevTailKeyRef.current = tailKey;
      pendingInitialSnapRef.current = false;
      return;
    }

    // 抽屉已打开并停留在当前会话：本人发送指令或原本位于底部时平滑跟到底部；向上翻阅历史时不强行打断
    const forced = forceScrollBottomRef.current;
    forceScrollBottomRef.current = false;
    if (prevTailKeyRef.current !== tailKey || forced) {
      prevTailKeyRef.current = tailKey;
      if (forced || isNearBottomRef.current) {
        isNearBottomRef.current = true;
        el.scrollTo({ top: el.scrollHeight, behavior: 'smooth' });
        lastScrollTopRef.current = el.scrollTop;
      }
    }
  }, [copilotOpen, messages, sending, loading]);

  const sendPrompt = async (textOverride?: string) => {
    const text = (textOverride ?? input).trim();
    if (!text || sending) return;
    if (!textOverride) {
      setInput('');
    }

    const tempUserMsg: AICopilotMessage = {
      id: -Date.now(),
      session_key: '',
      user_id: user?.id || 0,
      role: 'user',
      content: text,
      created_at: new Date().toISOString(),
    };
    forceScrollBottomRef.current = true;
    setMessages((prev) => [...prev, tempUserMsg]);
    setSending(true);

    try {
      const targetContactId = activeInboxContext?.contactId ?? activeInboxContactId;
      const res = await apiFetch<{
        user_message: AICopilotMessage;
        assistant_message: AICopilotMessage;
        pending_draft?: AIPendingDraft | null;
      }>('/api/v1/copilot/chat', {
        method: 'POST',
        body: JSON.stringify({
          message: text,
          ...(targetContactId ? { active_contact_id: targetContactId } : {}),
        }),
      });
      setMessages((prev) => {
        const cleaned = prev.filter((item) => item.id !== tempUserMsg.id);
        return [...cleaned, res.user_message, res.assistant_message];
      });
      await loadMessages();
    } catch (err: any) {
      setMessages((prev) => prev.filter((item) => item.id !== tempUserMsg.id));
      toast.error(err.message || 'AI 助理请求失败');
      if (!textOverride) {
        setInput(text);
      }
    } finally {
      setSending(false);
    }
  };

  // Consume external quick-action prompts triggered from InboxThreeColumn
  useEffect(() => {
    if (!copilotOpen || !pendingCopilotPrompt) return;
    const promptText = pendingCopilotPrompt.prompt;
    clearPendingCopilotPrompt();
    if (promptText.trim()) {
      void sendPrompt(promptText);
    }
  }, [copilotOpen, pendingCopilotPrompt]);

  const quickChips = useMemo(() => {
    const chips: { label: string; prompt: string; prefillOnly?: boolean }[] = [];

    if (activeInboxContext && !activeInboxContext.isGroup) {
      if (activeInboxContext.handoffReason) {
        chips.push({
          label: '💡 针对转人工拟稿',
          prompt: `当前客户「${activeInboxContext.displayName}」触发了转人工（原因：${activeInboxContext.handoffReason}）。请先结合客户最新消息检索企业知识库标准口径，然后调用 prepare_or_send_reply 为我生成一版专业、得体、可发送的双语回复草稿（不要编造未授权底价或收款账号）。`,
        });
      } else {
        chips.push({
          label: '✨ 帮回最新消息',
          prompt: `请读取当前客户「${activeInboxContext.displayName}」的最新沟通上下文并检索企业知识库，调用 prepare_or_send_reply 为我拟好一条准确自然的回复草稿（目标语种参考客户当前对话语言）。`,
        });
      }
      chips.push({
        label: '💬 总结客户诉求',
        prompt: `总结当前客户「${activeInboxContext.displayName}」的聊天记录、核心需求与下一步跟单建议`,
      });
      chips.push({
        label: '📚 查知识库',
        prompt: '查知识库：',
        prefillOnly: true,
      });
      chips.push({
        label: '📊 今日概览',
        prompt: '统计今日业务数据概览',
      });
      return chips;
    }

    chips.push({ label: '📊 今日数据概览', prompt: '统计今日业务数据概览' });
    chips.push({ label: '🔥 重点高意向客户', prompt: '帮我查找重点客户（qual_status=key）并按跟进紧迫度排序' });
    if (user?.role === 'admin') {
      chips.push({ label: '🛡️ 最近风控告警', prompt: '查看最近未处理的风控拦截与 AI 转人工告警' });
    }
    chips.push({ label: '📚 查知识库', prompt: '查知识库：', prefillOnly: true });
    return chips;
  }, [activeInboxContext, user?.role]);

  if (!copilotOpen) return null;

  const handleConfirmDraft = async (draftId: number) => {
    if (actingDraftIdRef.current !== null) return;
    actingDraftIdRef.current = draftId;
    setActingDraftId(draftId);
    try {
      await apiFetch(`/api/v1/copilot/drafts/${draftId}/confirm`, { method: 'POST' });
      toast.success('消息已通过 WhatsApp 通道确认发出');
    } catch (err: any) {
      toast.error(err.message || '发送草稿失败');
    } finally {
      actingDraftIdRef.current = null;
      setActingDraftId(null);
      await loadMessages();
    }
  };

  const handleCancelDraft = async (draftId: number) => {
    if (actingDraftIdRef.current !== null) return;
    actingDraftIdRef.current = draftId;
    setActingDraftId(draftId);
    try {
      await apiFetch(`/api/v1/copilot/drafts/${draftId}/cancel`, { method: 'POST' });
      toast.info('已取消该条待发草稿');
    } catch (err: any) {
      toast.error(err.message || '取消草稿失败');
    } finally {
      actingDraftIdRef.current = null;
      setActingDraftId(null);
      await loadMessages();
    }
  };

  const handleReconcileDraft = async (draftId: number) => {
    if (actingDraftIdRef.current !== null) return;
    actingDraftIdRef.current = draftId;
    setActingDraftId(draftId);
    try {
      const res = await apiFetch<{ draft: AIPendingDraft; changed: boolean }>(
        `/api/v1/copilot/drafts/${draftId}/reconcile`,
        { method: 'POST' }
      );
      if (res.draft?.status === 'sent') {
        toast.success('已核对确认：该草稿消息已发出');
      } else {
        toast.info('已完成核对：发送状态仍未确认，请先检查聊天记录再决定是否重新拟稿');
      }
    } catch (err: any) {
      toast.error(err.message || '核对发送状态失败');
    } finally {
      actingDraftIdRef.current = null;
      setActingDraftId(null);
      await loadMessages();
    }
  };

  const handleClear = async () => {
    if (actingDraftIdRef.current !== null) return;
    try {
      await apiFetch('/api/v1/copilot/messages', { method: 'DELETE' });
      setMessages([]);
      isNearBottomRef.current = true;
      lastScrollTopRef.current = 0;
      toast.info('已清空 AI 助理上下文');
    } catch (err: any) {
      toast.error(err.message || '清空失败');
      await loadMessages();
    }
  };

  const handleCopyPlain = async (rawContent: string) => {
    const plain = stripMarkdownPlain(rawContent);
    try {
      await navigator.clipboard.writeText(plain);
      toast.success('已复制纯文本内容');
    } catch {
      toast.error('复制失败，请检查浏览器剪贴板权限');
    }
  };

  const handleTurnReplyToDraft = (rawContent: string) => {
    if (!activeInboxContext) return;
    const summary = stripMarkdownPlain(rawContent).slice(0, 900);
    void sendPrompt(
      `请把以上参考信息整理成给当前客户「${activeInboxContext.displayName}」的正式回复，并调用 prepare_or_send_reply 生成待确认双语草稿（注意严格遵守客户实际沟通语种，不编造底价和收款账号）：\n\n${summary}`
    );
  };

  const handleFillPlainIntoComposer = (rawContent: string) => {
    const plain = stripMarkdownPlain(rawContent);
    if (!plain) return;
    if (activeInboxContext) {
      openContactInInbox(activeInboxContext.contactId);
    }
    fillInboxComposer({
      contactId: activeInboxContext?.contactId ?? null,
      chineseText: plain,
      finalText: plain,
      targetLang: activeInboxContext?.targetLang,
    });
  };

  const handleFillDraftIntoComposer = (draft: AIPendingDraft) => {
    openContactInInbox(draft.contact_id);
    fillInboxComposer({
      contactId: draft.contact_id,
      chineseText: draft.chinese_draft || draft.final_text,
      finalText: draft.final_text,
      targetLang: draft.target_lang,
    });
  };

  return (
    <aside className="w-[360px] xl:w-[400px] max-w-full shrink-0 h-full bg-white dark:bg-[#121826] border-l border-[#E2E8F0] dark:border-[#222B3C] flex flex-col min-h-0 select-text">
      {/* 顶栏 */}
      <header className="px-4 py-3 border-b border-[#E2E8F0] dark:border-[#222B3C] flex items-center justify-between gap-2.5 shrink-0">
        <div className="flex items-center gap-2.5 min-w-0">
          <div className="w-8 h-8 rounded-xl bg-gradient-to-br from-[#2563EB] to-indigo-600 text-white flex items-center justify-center shrink-0 shadow-sm">
            <Bot className="w-4 h-4" />
          </div>
          <div className="min-w-0">
            <div className="flex items-center gap-1.5">
              <h2 className="text-[14px] font-semibold text-[#0F172A] dark:text-white truncate">
                Sealo AI 业务助理
              </h2>
              <Badge
                variant={user?.role === 'admin' ? 'amber' : 'blue'}
                className="!text-[10px] !px-1.5 !py-0"
              >
                {user?.role === 'admin' ? '全局视野' : '本人视野'}
              </Badge>
            </div>
            <p className="text-[11px] text-[#64748B] dark:text-[#94A3B8] truncate">
              边聊边参谋 · 查知识库 / 拟稿填入 / 经营查数
            </p>
          </div>
        </div>

        <div className="flex items-center gap-1 shrink-0">
          <button
            type="button"
            disabled={actingDraftId !== null}
            onClick={handleClear}
            title="清空当前对话上下文"
            className="p-1.5 rounded-lg text-[#64748B] hover:text-rose-600 hover:bg-rose-50 dark:hover:bg-rose-950/40 transition-colors disabled:opacity-50"
          >
            <Trash2 className="w-4 h-4" />
          </button>
          <button
            type="button"
            onClick={() => setCopilotOpen(false)}
            title="收起 AI 助理侧栏"
            className="p-1.5 rounded-lg text-[#64748B] hover:text-[#0F172A] dark:hover:text-white hover:bg-[#F1F5F9] dark:hover:bg-[#1E293B] transition-colors"
          >
            <X className="w-4 h-4" />
          </button>
        </div>
      </header>

      {/* 当前锁定客户状态卡 & 转人工感知条 */}
      {activeInboxContext && (
        <div className="px-3.5 py-2.5 border-b border-[#E2E8F0] dark:border-[#222B3C] bg-[#F8FAFC] dark:bg-[#0E1421] space-y-2 shrink-0">
          <div className="flex items-center justify-between gap-2">
            <button
              type="button"
              onClick={() => openContactInInbox(activeInboxContext.contactId)}
              className="flex items-center gap-1.5 min-w-0 text-left hover:text-[#2563EB] transition-colors"
              title="定位到该客户会话"
            >
              <UserCheck className="w-3.5 h-3.5 text-[#2563EB] shrink-0" />
              <span className="text-xs font-semibold text-[#0F172A] dark:text-white truncate">
                {activeInboxContext.displayName}
              </span>
              {activeInboxContext.countryCode && (
                <span className="text-[10.5px] font-mono px-1.5 py-px rounded bg-[#E2E8F0]/70 dark:bg-[#1E293B] text-[#475569] dark:text-[#94A3B8] shrink-0">
                  {activeInboxContext.countryCode}
                </span>
              )}
            </button>
            <div className="flex items-center gap-1.5 shrink-0">
              <Badge variant="neutral" className="!text-[10px] !px-1.5 !py-0">
                {activeInboxContext.targetLang === '__RAW__'
                  ? '原文直发'
                  : activeInboxContext.targetLang || 'English'}
              </Badge>
              <span
                className={`inline-flex items-center gap-1 text-[10.5px] font-medium px-1.5 py-0.5 rounded-full ${
                  activeInboxContext.aiTakeover
                    ? 'bg-emerald-50 text-emerald-700 dark:bg-emerald-950/50 dark:text-emerald-300'
                    : 'bg-slate-100 text-[#475569] dark:bg-[#1E293B] dark:text-[#94A3B8]'
                }`}
              >
                <span
                  className={`w-1.5 h-1.5 rounded-full ${
                    activeInboxContext.aiTakeover ? 'bg-emerald-500' : 'bg-slate-400'
                  }`}
                />
                {activeInboxContext.aiTakeover ? 'AI托管' : '人工'}
              </span>
            </div>
          </div>

          {activeInboxContext.handoffReason && (
            <div className="p-2 rounded-lg bg-amber-50/90 dark:bg-amber-950/35 border border-amber-200/90 dark:border-amber-800/60 space-y-1.5">
              <div className="flex items-start gap-1.5 text-[11px] text-amber-800 dark:text-amber-300 leading-snug">
                <AlertTriangle className="w-3.5 h-3.5 shrink-0 mt-0.5 text-amber-600 dark:text-amber-400" />
                <span className="line-clamp-2">
                  <span className="font-semibold">转人工待跟进：</span>
                  {activeInboxContext.handoffReason}
                </span>
              </div>
              <button
                type="button"
                disabled={sending}
                onClick={() =>
                  void sendPrompt(
                    `当前客户「${activeInboxContext.displayName}」触发了转人工（原因：${activeInboxContext.handoffReason}）。请先结合客户最新消息检索企业知识库，再用客户使用的语言通过 prepare_or_send_reply 生成一版专业谈判/应对回复草稿（严禁编造未授权底价或收款账号）。`
                  )
                }
                className="w-full h-7 rounded-md bg-amber-600 hover:bg-amber-700 disabled:opacity-50 text-white text-[11px] font-semibold flex items-center justify-center gap-1.5 transition-colors"
              >
                <Sparkles className="w-3 h-3" />
                <span>针对转人工诉求拟定应对回复</span>
              </button>
            </div>
          )}
        </div>
      )}

      {/* 场景化快捷能力胶囊 */}
      <div className="px-3.5 py-2 border-b border-[#E2E8F0] dark:border-[#222B3C] bg-white dark:bg-[#121826] flex flex-wrap gap-1.5 shrink-0">
        {quickChips.map((chip) => (
          <button
            key={chip.label}
            type="button"
            disabled={sending && !chip.prefillOnly}
            onClick={() => {
              if (chip.prefillOnly) {
                setInput(chip.prompt);
                inputRef.current?.focus();
              } else {
                void sendPrompt(chip.prompt);
              }
            }}
            className="px-2.5 py-1 rounded-full text-[11px] font-medium bg-[#F8FAFC] dark:bg-[#161E2E] border border-[#E2E8F0] dark:border-[#2A3548] text-[#334155] dark:text-[#CBD5E1] hover:border-[#2563EB] hover:text-[#2563EB] hover:bg-[#EFF6FF]/60 dark:hover:bg-[#1E3A8A]/25 transition-colors disabled:opacity-50"
          >
            {chip.label}
          </button>
        ))}
      </div>

      {/* 对话内容流 */}
      <div
        ref={listScrollRef}
        onScroll={handleListScroll}
        className="flex-1 overflow-y-auto px-3.5 py-3.5 space-y-3 bg-[#F8FAFC]/70 dark:bg-[#0B0F19]"
      >
        {loading && messages.length === 0 ? (
          <div className="py-12 flex items-center justify-center gap-2 text-xs text-[#64748B]">
            <Loader2 className="w-4 h-4 animate-spin" />
            <span>正在加载对话上下文...</span>
          </div>
        ) : messages.length === 0 ? (
          <div className="p-3.5 rounded-xl bg-white dark:bg-[#121826] border border-[#E2E8F0] dark:border-[#222B3C] space-y-2.5 text-xs text-[#475569] dark:text-[#94A3B8]">
            <div className="flex items-center gap-2 text-[#0F172A] dark:text-white font-semibold text-[13px]">
              <Sparkles className="w-4 h-4 text-[#2563EB]" />
              <span>你的外贸随身参谋已就绪</span>
            </div>
            <ul className="space-y-1.5 list-disc pl-4 leading-relaxed text-[11.5px]">
              <li>边看左侧客户聊天边提问，不会遮挡或关闭聊天框</li>
              <li>「查一下 HD-420 卫衣面料参数和 50 件批发价」</li>
              <li>「总结当前客户诉求，按知识库帮我拟一条外语回复」</li>
              <li>生成的回复可一键「填入左侧输入框」微调，或直接发送</li>
            </ul>
            <div className="pt-1 flex items-center gap-1.5 text-[11px] text-emerald-700 dark:text-emerald-400">
              <ShieldCheck className="w-3.5 h-3.5 shrink-0" />
              <span>严格受当前账号 RBAC 权限隔离与 Sealo Shield 风控保护</span>
            </div>
          </div>
        ) : (
          messages.map((m) => {
            const isUser = m.role === 'user';
            const traces = parseToolTraces(m.tool_calls_json);
            const groupedTraces = groupToolTraces(traces);
            const tracesExpanded = Boolean(expandedTraceMsgIds[m.id]);
            const draft = m.draft;

            return (
              <div
                key={m.id}
                className={`flex flex-col ${isUser ? 'items-end' : 'items-start'} gap-1.5`}
              >
                {!isUser && groupedTraces.length > 0 && (
                  <div className="w-full max-w-[96%] space-y-1">
                    <button
                      type="button"
                      onClick={() =>
                        setExpandedTraceMsgIds((prev) => ({
                          ...prev,
                          [m.id]: !prev[m.id],
                        }))
                      }
                      className="inline-flex items-center flex-wrap gap-1 px-2 py-0.5 rounded-md bg-[#EFF6FF]/90 dark:bg-[#1E3A8A]/30 border border-[#BFDBFE]/70 dark:border-[#1E40AF]/60 text-[#1D4ED8] dark:text-[#93C5FD] text-[10.5px] font-medium hover:bg-[#DBEAFE]/70 transition-colors"
                      title="点击查看工具调用参数与耗时"
                    >
                      {groupedTraces.map((grp, i) => (
                        <span key={grp.tool} className="inline-flex items-center gap-1">
                          {i > 0 && <span className="opacity-40">·</span>}
                          {grp.tool === 'search_knowledge' || grp.tool === 'get_knowledge_item' ? (
                            <BookOpen className="w-2.5 h-2.5 shrink-0" />
                          ) : (
                            <Wrench className="w-2.5 h-2.5 shrink-0" />
                          )}
                          <span>
                            {grp.label}
                            {grp.items.length > 1 ? ` ×${grp.items.length}` : ''}
                          </span>
                        </span>
                      ))}
                      {tracesExpanded ? (
                        <ChevronUp className="w-3 h-3 ml-0.5 opacity-70" />
                      ) : (
                        <ChevronDown className="w-3 h-3 ml-0.5 opacity-70" />
                      )}
                    </button>

                    {tracesExpanded && (
                      <div className="p-2 rounded-lg bg-white dark:bg-[#121826] border border-[#E2E8F0] dark:border-[#243045] space-y-1 text-[10.5px] text-[#475569] dark:text-[#94A3B8]">
                        {traces.map((tr, idx) => (
                          <div
                            key={`${m.id}-detail-${idx}`}
                            className="flex items-center justify-between gap-2 font-mono"
                          >
                            <span className="truncate">
                              <span className="font-sans font-medium text-[#0F172A] dark:text-[#E2E8F0]">
                                {TOOL_LABELS[tr.tool] || tr.tool}
                              </span>
                              {tr.args ? ` (${formatTraceArgsPreview(tr.args)})` : ''}
                            </span>
                            <span className="shrink-0 text-[#94A3B8]">{tr.duration_ms}ms</span>
                          </div>
                        ))}
                      </div>
                    )}
                  </div>
                )}

                {isUser ? (
                  <div className="max-w-[90%] rounded-2xl rounded-br-sm px-3.5 py-2 text-[12.5px] leading-relaxed whitespace-pre-wrap break-words bg-[#2563EB] text-white shadow-sm">
                    {m.content}
                  </div>
                ) : (
                  <div className="w-full max-w-[96%] rounded-2xl rounded-bl-sm px-3.5 py-2.5 bg-white dark:bg-[#161E2E] border border-[#E2E8F0] dark:border-[#243045] shadow-sm space-y-2">
                    <CopilotMarkdown content={m.content} />

                    {m.id > 0 && (
                      <div className="pt-1.5 border-t border-[#F1F5F9] dark:border-[#222B3C] flex items-center gap-1.5 flex-wrap">
                        <button
                          type="button"
                          onClick={() => void handleCopyPlain(m.content)}
                          className="inline-flex items-center gap-1 px-2 py-1 rounded-md text-[11px] font-medium text-[#64748B] hover:text-[#0F172A] dark:hover:text-white hover:bg-[#F1F5F9] dark:hover:bg-[#1E293B] transition-colors"
                          title="复制无格式纯文本"
                        >
                          <Copy className="w-3 h-3" />
                          <span>复制</span>
                        </button>

                        {!draft && activeInboxContext && !activeInboxContext.isGroup && (
                          <>
                            <button
                              type="button"
                              disabled={sending}
                              onClick={() => handleTurnReplyToDraft(m.content)}
                              className="inline-flex items-center gap-1 px-2 py-1 rounded-md text-[11px] font-medium text-[#2563EB] dark:text-[#60A5FA] hover:bg-[#EFF6FF] dark:hover:bg-[#1E3A8A]/35 transition-colors disabled:opacity-50"
                              title="基于以上内容直接生成目标语言的双语回复草稿"
                            >
                              <Sparkles className="w-3 h-3" />
                              <span>转成回复草稿</span>
                            </button>
                            <button
                              type="button"
                              onClick={() => handleFillPlainIntoComposer(m.content)}
                              className="inline-flex items-center gap-1 px-2 py-1 rounded-md text-[11px] font-medium text-[#475569] dark:text-[#CBD5E1] hover:text-[#2563EB] hover:bg-[#F1F5F9] dark:hover:bg-[#1E293B] transition-colors"
                              title="直接填入左侧聊天输入框进行修改"
                            >
                              <CornerUpLeft className="w-3 h-3" />
                              <span>填入输入框</span>
                            </button>
                          </>
                        )}
                      </div>
                    )}
                  </div>
                )}

                {!isUser && draft && (
                  <div className="w-full max-w-[98%] rounded-xl bg-white dark:bg-[#161E2E] border border-[#BFDBFE] dark:border-[#2A3548] p-3 space-y-2.5 shadow-sm">
                    <div className="flex items-center justify-between gap-2 flex-wrap">
                      <div className="flex items-center gap-1.5 min-w-0">
                        <span className="text-xs font-semibold text-[#0F172A] dark:text-white truncate">
                          待发给：{draft.contact_name}
                        </span>
                        <button
                          type="button"
                          onClick={() => openContactInInbox(draft.contact_id)}
                          title="前往收件箱查看该客户"
                          className="inline-flex items-center text-[11px] text-[#2563EB] hover:underline shrink-0"
                        >
                          定位 <ArrowUpRight className="w-3 h-3" />
                        </button>
                      </div>
                      <Badge
                        variant={
                          draft.status === 'pending'
                            ? 'amber'
                            : draft.status === 'sending'
                            ? 'blue'
                            : draft.status === 'sent'
                            ? 'emerald'
                            : draft.status === 'failed' || draft.status === 'delivery_unknown'
                            ? 'rose'
                            : 'neutral'
                        }
                      >
                        {draft.status === 'pending'
                          ? '待确认发送'
                          : draft.status === 'sending'
                          ? '发送中...'
                          : draft.status === 'sent'
                          ? '已发出'
                          : draft.status === 'delivery_unknown'
                          ? '状态待核实'
                          : draft.status === 'failed'
                          ? '发送失败/需核实'
                          : draft.status === 'cancelled'
                          ? '已取消'
                          : '已过期'}
                      </Badge>
                    </div>

                    <div className="text-[11px] text-[#64748B] dark:text-[#94A3B8] flex items-center gap-2 flex-wrap">
                      <span>通道：{draft.channel_name}</span>
                      <span>·</span>
                      <span>
                        语种：{draft.target_lang === '__RAW__' ? '原文直发' : draft.target_lang}
                      </span>
                    </div>

                    <div className="p-2.5 rounded-lg bg-[#F8FAFC] dark:bg-[#0D121D] border border-[#E2E8F0] dark:border-[#222B3C] space-y-1.5">
                      <div className="text-[12.5px] font-medium text-[#0F172A] dark:text-white whitespace-pre-wrap leading-relaxed">
                        {draft.final_text}
                      </div>
                      {draft.chinese_draft && draft.chinese_draft !== draft.final_text && (
                        <div className="text-[11px] text-[#64748B] dark:text-[#94A3B8] pt-1 border-t border-[#E2E8F0]/80 dark:border-[#222B3C] leading-relaxed">
                          中文原意：{draft.chinese_draft}
                        </div>
                      )}
                    </div>

                    {(draft.status === 'failed' || draft.status === 'delivery_unknown') && (
                      <div className="text-[11px] text-rose-700 dark:text-rose-300 bg-rose-50/80 dark:bg-rose-950/30 border border-rose-200/80 dark:border-rose-800/60 rounded-lg px-2.5 py-1.5 leading-snug">
                        {draft.delivery_error ||
                          '发送未确认完成，为防重复发送已锁定，请先核对左侧聊天记录后再决定是否重新拟稿。'}
                      </div>
                    )}

                    <div className="flex items-center justify-between gap-1.5 flex-wrap pt-0.5">
                      <button
                        type="button"
                        onClick={() => handleFillDraftIntoComposer(draft)}
                        className="ui-btn-secondary h-7 px-2.5 text-[11px]"
                        title="把这段话填回左侧聊天输入框微调后再发"
                      >
                        <CornerUpLeft className="w-3 h-3" />
                        <span>填入输入框微调</span>
                      </button>

                      {(draft.status === 'delivery_unknown' ||
                        (draft.status === 'sending' && actingDraftId !== draft.id)) && (
                        <button
                          type="button"
                          disabled={actingDraftId === draft.id}
                          onClick={() => handleReconcileDraft(draft.id)}
                          className="ui-btn-secondary h-7 px-2.5 text-[11px]"
                        >
                          {actingDraftId === draft.id ? (
                            <Loader2 className="w-3 h-3 animate-spin" />
                          ) : (
                            <ShieldCheck className="w-3 h-3" />
                          )}
                          <span>核对发送状态</span>
                        </button>
                      )}

                      {draft.status === 'pending' && (
                        <div className="flex items-center gap-1.5">
                          <button
                            type="button"
                            disabled={actingDraftId === draft.id}
                            onClick={() => handleCancelDraft(draft.id)}
                            className="ui-btn-secondary h-7 px-2.5 text-[11px]"
                          >
                            <Ban className="w-3 h-3" />
                            <span>取消</span>
                          </button>
                          <button
                            type="button"
                            disabled={actingDraftId === draft.id}
                            onClick={() => handleConfirmDraft(draft.id)}
                            className="ui-btn-primary h-7 px-3 text-[11px]"
                          >
                            {actingDraftId === draft.id ? (
                              <Loader2 className="w-3 h-3 animate-spin" />
                            ) : (
                              <Check className="w-3 h-3" />
                            )}
                            <span>确认发送</span>
                          </button>
                        </div>
                      )}
                    </div>
                  </div>
                )}
              </div>
            );
          })
        )}

        {sending && (
          <div className="flex items-center gap-2 text-xs text-[#64748B] px-1">
            <Loader2 className="w-3.5 h-3.5 animate-spin text-[#2563EB]" />
            <span>AI 正在检索数据与知识库并组织答复...</span>
          </div>
        )}
      </div>

      {/* 底部输入框 */}
      <div className="p-3 border-t border-[#E2E8F0] dark:border-[#222B3C] bg-white dark:bg-[#121826] space-y-1.5 shrink-0">
        <div className="flex items-end gap-2">
          <textarea
            ref={inputRef}
            rows={2}
            value={input}
            onChange={(e) => setInput(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Enter' && !e.shiftKey) {
                e.preventDefault();
                void sendPrompt();
              }
            }}
            placeholder={
              activeInboxContext
                ? `针对「${activeInboxContext.displayName}」提问、查知识库或拟定回复...`
                : '输入指令：查客户 / 查知识库 / 看概览 / 总结记录...'
            }
            className="flex-1 resize-none rounded-xl border border-[#CBD5E1] dark:border-[#2A3548] bg-[#F8FAFC] dark:bg-[#0D121D] px-3 py-2 text-[12.5px] text-[#0F172A] dark:text-white placeholder:text-[#94A3B8] focus:outline-none focus:border-[#2563EB]"
          />
          <button
            type="button"
            disabled={!input.trim() || sending}
            onClick={() => void sendPrompt()}
            className="h-[54px] px-3.5 rounded-xl bg-[#2563EB] hover:bg-[#1D4ED8] disabled:opacity-45 text-white flex items-center justify-center transition-colors shrink-0"
            title="发送指令 (Enter)"
          >
            {sending ? <Loader2 className="w-4 h-4 animate-spin" /> : <Send className="w-4 h-4" />}
          </button>
        </div>
        <div className="text-[10.5px] text-[#94A3B8] flex items-center justify-between gap-2">
          <span>Enter 发送 · Shift+Enter 换行</span>
          <span>支持直接回复“确认”或“取消”待发草稿</span>
        </div>
      </div>
    </aside>
  );
};
