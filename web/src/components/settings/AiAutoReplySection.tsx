import React, { useRef, useState } from 'react';
import { Bot, Eye, Pencil, RotateCcw, Save, Sparkles } from 'lucide-react';
import { Badge, Switch } from '../ui/Primitives';
import { toast } from '../ui/Toast';
import { AUTO_REPLY_REQUIRED_JSON_KEYS, PROMPT_PLACEHOLDERS } from './types';

interface AiAutoReplySectionProps {
  companyName: string;
  autoReplyEnabled: boolean;
  onChangeAutoReplyEnabled: (val: boolean) => void;
  autoEnableNewLeads: boolean;
  onChangeAutoEnableNewLeads: (val: boolean) => void;
  autoPauseOnHuman: boolean;
  onChangeAutoPauseOnHuman: (val: boolean) => void;
  debounceSeconds: number;
  onChangeDebounceSeconds: (val: number) => void;
  humanLikeReply: boolean;
  onChangeHumanLikeReply: (val: boolean) => void;
  maxReplyBubbles: number;
  onChangeMaxReplyBubbles: (val: number) => void;
  interBubbleDelayMs: number;
  onChangeInterBubbleDelayMs: (val: number) => void;
  companyPersona: string;
  onChangeCompanyPersona: (val: string) => void;
  handoffRules: string;
  onChangeHandoffRules: (val: string) => void;
  knowledgeBase: string;
  onChangeKnowledgeBase: (val: string) => void;
  autoReplySystemPrompt: string;
  onChangeAutoReplySystemPrompt: (val: string) => void;
  defaultAutoReplyPrompt: string;
  dirty: boolean;
  saving: boolean;
  onReset: () => void;
  onSave: () => void;
  onNavigateAiService: () => void;
}

export const AiAutoReplySection: React.FC<AiAutoReplySectionProps> = ({
  companyName,
  autoReplyEnabled,
  onChangeAutoReplyEnabled,
  autoEnableNewLeads,
  onChangeAutoEnableNewLeads,
  autoPauseOnHuman,
  onChangeAutoPauseOnHuman,
  debounceSeconds,
  onChangeDebounceSeconds,
  humanLikeReply,
  onChangeHumanLikeReply,
  maxReplyBubbles,
  onChangeMaxReplyBubbles,
  interBubbleDelayMs,
  onChangeInterBubbleDelayMs,
  companyPersona,
  onChangeCompanyPersona,
  handoffRules,
  onChangeHandoffRules,
  knowledgeBase,
  onChangeKnowledgeBase,
  autoReplySystemPrompt,
  onChangeAutoReplySystemPrompt,
  defaultAutoReplyPrompt,
  dirty,
  saving,
  onReset,
  onSave,
  onNavigateAiService,
}) => {
  const [previewPromptMode, setPreviewPromptMode] = useState(false);
  const promptTextareaRef = useRef<HTMLTextAreaElement | null>(null);

  const renderPromptPreview = () => {
    const replacements: Record<string, string> = {
      '{{company_name}}': companyName.trim() || 'Our Company',
      '{{persona}}':
        companyPersona.trim() ||
        '专业、热情、响应迅速的外贸业务顾问，擅长用礼貌简洁的商务语言解答产品规格、MOQ 与交期问题。',
      '{{knowledge_base}}':
        knowledgeBase.trim() ||
        '暂无额外产品文档；请礼貌确认客户具体型号、数量与交付国家，不要凭空编造价格、交期或收款信息。',
      '{{handoff_rules}}':
        handoffRules.trim() ||
        '当客户要求最低底价、特殊账期、OEM定制开模细节、售后索赔投诉，或明确要求人工/语音通话时，转人工处理。',
      '{{target_lang}}': 'English',
    };
    const tpl = autoReplySystemPrompt.trim() || defaultAutoReplyPrompt;
    let rendered = tpl.replace(
      /\{\{(company_name|persona|knowledge_base|handoff_rules|target_lang)\}\}/g,
      (match) => replacements[match] ?? match
    );
    const missingKey = AUTO_REPLY_REQUIRED_JSON_KEYS.some((k) => !rendered.includes(k));
    if (humanLikeReply && !rendered.includes('"reply_segments"')) {
      const mb = Math.max(1, Math.min(4, maxReplyBubbles || 3));
      rendered += `\n\n【真人即时聊天与拆气泡表达约束】\n1. 像真人在 WhatsApp 手机端聊天：使用地道口语短句，总篇幅控制在 1~3 句；若客户提问宽泛，先答核心规则再顺势追问 1 个关键问题，严禁一次罗列整张目录/价格表，严禁使用 **、#、1) 2) 3) 或 - 列表排版符号。\n2. 如回复包含“核心结论 + 补充或追问”，请拆为 2~${mb} 条独立短气泡放入 "reply_segments" 数组（并在 "zh_segments" 提供对应简体中文译文），简单 1 句话答复只放 1 条。`;
    }
    if (missingKey) {
      rendered +=
        '\n\n\n【系统输出格式硬性约束（自动补齐）】\n请使用 English 编写回复内容（放入 "reply_text"），在 "zh_translation" 提供简体中文译文；必须且仅输出一个合法的 JSON 对象，严格包含以下字段：\n{"should_reply": boolean, "reply_text": string, "zh_translation": string, "need_human": boolean, "handoff_reason": string}';
    }
    return rendered;
  };

  const handleInsertPlaceholder = (token: string) => {
    setPreviewPromptMode(false);
    const el = promptTextareaRef.current;
    if (!el) {
      onChangeAutoReplySystemPrompt(`${autoReplySystemPrompt}${token}`);
      return;
    }
    const start = el.selectionStart ?? autoReplySystemPrompt.length;
    const end = el.selectionEnd ?? start;
    const next =
      autoReplySystemPrompt.slice(0, start) + token + autoReplySystemPrompt.slice(end);
    onChangeAutoReplySystemPrompt(next);
    window.requestAnimationFrame(() => {
      el.focus();
      const pos = start + token.length;
      el.setSelectionRange(pos, pos);
    });
  };

  const handleRestoreDefaultPrompt = () => {
    onChangeAutoReplySystemPrompt(defaultAutoReplyPrompt);
    setPreviewPromptMode(false);
    toast.info('已恢复默认中文提示词模板，请点击「保存托管策略」生效');
  };

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    onSave();
  };

  return (
    <form onSubmit={handleSubmit} className="ui-card overflow-hidden">
      <div className="px-6 py-4 border-b border-[#E2E8F0] dark:border-[#222B3C] flex items-start justify-between flex-wrap gap-4">
        <div className="flex items-start gap-3">
          <div className="w-9 h-9 rounded-xl bg-emerald-50 dark:bg-emerald-950/50 text-emerald-600 dark:text-emerald-400 flex items-center justify-center shrink-0">
            <Bot className="w-4 h-4" />
          </div>
          <div>
            <div className="flex items-center gap-2 flex-wrap">
              <h2 className="text-[14.5px] font-semibold text-[#0F172A] dark:text-white">
                AI 客户自动回复托管策略
              </h2>
              <Badge variant={autoReplyEnabled ? 'emerald' : 'neutral'} dot>
                {autoReplyEnabled ? '自动回复已启用' : '自动回复已关闭'}
              </Badge>
              {dirty && (
                <Badge variant="amber" dot>
                  未保存修改
                </Badge>
              )}
            </div>
            <p className="text-xs text-[#64748B] dark:text-[#94A3B8] mt-0.5 leading-relaxed">
              对开启「AI 托管」的 1v1 客户真实自动应答（支持扫码号与官方 API，强制经过 Sealo Shield 风控校验；对外 AI 与内部查数工具物理隔离）。
            </p>
          </div>
        </div>

        <div className="flex items-center gap-2 shrink-0">
          {dirty && (
            <button
              type="button"
              disabled={saving}
              onClick={onReset}
              className="h-[34px] px-3 rounded-lg text-xs font-medium text-[#64748B] hover:text-[#0F172A] dark:hover:text-white inline-flex items-center gap-1.5 transition-colors disabled:opacity-50"
            >
              <RotateCcw className="w-3.5 h-3.5" />
              <span>放弃修改</span>
            </button>
          )}
          <button
            type="submit"
            disabled={saving}
            className="ui-btn-primary h-[34px] px-4 text-xs"
          >
            <Save className="w-3.5 h-3.5" />
            <span>{saving ? '保存中...' : '保存托管策略'}</span>
          </button>
        </div>
      </div>

      <div className="p-6 space-y-5">
        <div className="flex items-center justify-between gap-4 flex-wrap pb-4 border-b border-dashed border-[#E2E8F0] dark:border-[#222B3C]">
          <div className="space-y-1">
            <div className="flex items-center gap-2.5 flex-wrap">
              <span className="text-[13.5px] font-semibold text-[#0F172A] dark:text-white">
                启用客户 AI 自动回复托管总开关
              </span>
              <button
                type="button"
                onClick={onNavigateAiService}
                className="inline-flex items-center gap-1 px-2.5 py-0.5 rounded-full text-[11px] font-semibold bg-[#EFF6FF] dark:bg-[#1E3A8A]/40 text-[#2563EB] dark:text-[#93C5FD] border border-[#BFDBFE] dark:border-[#1E40AF] hover:bg-blue-100 dark:hover:bg-[#1E3A8A]/60 transition-colors"
              >
                <Sparkles className="w-3 h-3" />
                <span>前往 AI 智能客服中心管理多语言向量知识库与模拟测试 →</span>
              </button>
            </div>
            <p className="text-xs text-[#64748B] dark:text-[#94A3B8]">
              关闭后所有客户会话将不再触发自动应答，仅保留人工收发与 AI 辅助翻译。
            </p>
          </div>
          <Switch
            checked={autoReplyEnabled}
            onChange={onChangeAutoReplyEnabled}
            label="启用客户 AI 自动回复"
          />
        </div>

        <div className="grid grid-cols-1 md:grid-cols-3 gap-3">
          <div className="p-3 rounded-xl bg-[#F8FAFC] dark:bg-[#0D121D] border border-[#E2E8F0] dark:border-[#222B3C] flex items-center justify-between gap-3">
            <div>
              <div className="text-xs font-semibold text-[#0F172A] dark:text-white">
                新进线默认开启托管
              </div>
              <div className="text-[11px] text-[#64748B] mt-0.5">
                新客户首次发消息自动托管
              </div>
            </div>
            <Switch
              checked={autoEnableNewLeads}
              onChange={onChangeAutoEnableNewLeads}
              label="新客户默认开启 AI 托管"
            />
          </div>

          <div className="p-3 rounded-xl bg-[#F8FAFC] dark:bg-[#0D121D] border border-[#E2E8F0] dark:border-[#222B3C] flex items-center justify-between gap-3">
            <div>
              <div className="text-xs font-semibold text-[#0F172A] dark:text-white">
                人工回复自动暂停
              </div>
              <div className="text-[11px] text-[#64748B] mt-0.5">
                工作台/手机插话即切回人工
              </div>
            </div>
            <Switch
              checked={autoPauseOnHuman}
              onChange={onChangeAutoPauseOnHuman}
              label="人工介入自动暂停 AI 托管"
            />
          </div>

          <div className="p-3 rounded-xl bg-[#F8FAFC] dark:bg-[#0D121D] border border-[#E2E8F0] dark:border-[#222B3C] flex items-center justify-between gap-3">
            <div>
              <div className="text-xs font-semibold text-[#0F172A] dark:text-white">
                连发防抖聚合（秒）
              </div>
              <div className="text-[11px] text-[#64748B] mt-0.5">
                合并买家连续多条消息后回复
              </div>
            </div>
            <input
              type="number"
              min={0}
              max={30}
              value={debounceSeconds}
              onChange={(e) => onChangeDebounceSeconds(Number(e.target.value))}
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
              checked={humanLikeReply}
              onChange={onChangeHumanLikeReply}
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
              value={maxReplyBubbles}
              onChange={(e) => onChangeMaxReplyBubbles(Number(e.target.value))}
              disabled={!humanLikeReply}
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
              value={interBubbleDelayMs}
              onChange={(e) => onChangeInterBubbleDelayMs(Number(e.target.value))}
              disabled={!humanLikeReply}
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
              value={companyPersona}
              onChange={(e) => onChangeCompanyPersona(e.target.value)}
              placeholder="例如：专业外贸顾问，礼貌简洁，优先确认产品型号、数量和目的港..."
              className="w-full ui-input h-auto py-2.5 text-xs leading-relaxed"
            />
          </div>
          <div className="space-y-1.5">
            <label className="block text-xs font-medium text-[#334155] dark:text-[#CBD5E1]">
              自动转人工触发边界规则 (Handoff Rules)
            </label>
            <textarea
              rows={3}
              value={handoffRules}
              onChange={(e) => onChangeHandoffRules(e.target.value)}
              placeholder="例如：索要底价/特殊账期、售后索赔、要求语音通话时暂停托管并告警通知管理员..."
              className="w-full ui-input h-auto py-2.5 text-xs leading-relaxed"
            />
          </div>
        </div>

        <div className="space-y-1.5">
          <label className="block text-xs font-medium text-[#334155] dark:text-[#CBD5E1]">
            企业产品目录与常见问答知识库 (Knowledge Base)
          </label>
          <textarea
            rows={4}
            value={knowledgeBase}
            onChange={(e) => onChangeKnowledgeBase(e.target.value)}
            placeholder="录入公司主营产品、MOQ、常规交期、认证资质、打样政策及允许对外报价的范围，对外 AI 将严格依据此内容作答..."
            className="w-full ui-input h-auto py-2.5 text-xs leading-relaxed"
          />
        </div>

        <div className="space-y-2 pt-1">
          <div className="flex items-center justify-between gap-2 flex-wrap">
            <label className="block text-xs font-medium text-[#334155] dark:text-[#CBD5E1]">
              对外 AI 自动回复系统提示词模板 (System Prompt)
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
                    <span>返回编辑模板</span>
                  </>
                ) : (
                  <>
                    <Eye className="w-3 h-3" />
                    <span>预览拼装效果</span>
                  </>
                )}
              </button>
              <button
                type="button"
                onClick={handleRestoreDefaultPrompt}
                className="ui-btn-secondary h-7 px-2.5 text-[11.5px]"
              >
                <RotateCcw className="w-3 h-3" />
                <span>恢复默认模板</span>
              </button>
            </div>
          </div>

          {!previewPromptMode && (
            <div className="flex items-center gap-1.5 flex-wrap">
              <span className="text-[11px] text-[#64748B] dark:text-[#94A3B8]">
                点击插入占位符：
              </span>
              {PROMPT_PLACEHOLDERS.map((ph) => (
                <button
                  key={ph.token}
                  type="button"
                  onClick={() => handleInsertPlaceholder(ph.token)}
                  className="inline-flex items-center gap-1 px-2 py-0.5 rounded-md text-[11px] font-mono bg-[#F1F5F9] dark:bg-[#161F30] hover:bg-blue-50 dark:hover:bg-blue-950/50 text-[#334155] dark:text-[#CBD5E1] hover:text-[#2563EB] dark:hover:text-[#60A5FA] border border-[#E2E8F0] dark:border-[#243045] transition-colors"
                  title={`插入 ${ph.label}`}
                >
                  <span>{ph.token}</span>
                  <span className="font-sans text-[10.5px] text-[#64748B] dark:text-[#94A3B8]">
                    {ph.label}
                  </span>
                </button>
              ))}
            </div>
          )}

          {previewPromptMode ? (
            <pre className="w-full p-3 rounded-xl bg-[#F8FAFC] dark:bg-[#0B0F19] border border-[#E2E8F0] dark:border-[#222B3C] font-mono text-[11.5px] leading-relaxed text-[#0F172A] dark:text-[#E2E8F0] whitespace-pre-wrap break-words max-h-[340px] overflow-y-auto">
              {renderPromptPreview()}
            </pre>
          ) : (
            <textarea
              ref={promptTextareaRef}
              rows={12}
              value={autoReplySystemPrompt}
              onChange={(e) => onChangeAutoReplySystemPrompt(e.target.value)}
              placeholder="输入对外 AI 自动回复的 System Prompt 模板，支持 {{company_name}} / {{persona}} / {{knowledge_base}} / {{handoff_rules}} / {{target_lang}} 占位符..."
              className="w-full ui-input h-auto py-2.5 font-mono text-[11.5px] leading-relaxed"
            />
          )}

          <p className="text-[11px] text-[#64748B] dark:text-[#94A3B8] leading-relaxed">
            运行时会自动将上方「企业名称、人设、知识库、转人工规则、客户目标语种」注入占位符（预览模式以{' '}
            <code className="font-mono">English</code> 作为示例语种）；若自定义模板中误删了 JSON 返回字段要求，后端会自动补齐格式约束以确保解析不报错。
          </p>
        </div>
      </div>

      <div className="px-6 py-4 bg-[#F8FAFC] dark:bg-[#0F1522] border-t border-[#E2E8F0] dark:border-[#222B3C] flex items-center justify-end gap-2.5">
        {dirty && (
          <button
            type="button"
            disabled={saving}
            onClick={onReset}
            className="ui-btn-secondary"
          >
            <RotateCcw className="w-3.5 h-3.5" />
            <span>放弃修改</span>
          </button>
        )}
        <button type="submit" disabled={saving} className="ui-btn-primary">
          <Save className="w-4 h-4" />
          <span>{saving ? '正在保存...' : '保存托管策略'}</span>
        </button>
      </div>
    </form>
  );
};
