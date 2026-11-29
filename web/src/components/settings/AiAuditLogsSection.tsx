import React, { useState } from 'react';
import { ChevronDown, ChevronUp, Copy, RefreshCw, ScrollText } from 'lucide-react';
import { AIRunLog } from '../../lib/api';
import { Badge, SegmentedTabs } from '../ui/Primitives';
import { toast } from '../ui/Toast';

export type AuditLogProfileFilter = 'all' | 'customer_auto_reply' | 'internal_copilot';

interface AiAuditLogsSectionProps {
  runs: AIRunLog[];
  loading: boolean;
  profileFilter: AuditLogProfileFilter;
  onChangeProfileFilter: (val: AuditLogProfileFilter) => void;
  onRefresh: () => void;
}

export const AiAuditLogsSection: React.FC<AiAuditLogsSectionProps> = ({
  runs,
  loading,
  profileFilter,
  onChangeProfileFilter,
  onRefresh,
}) => {
  const [expandedRunIds, setExpandedRunIds] = useState<Record<number, boolean>>({});

  const toggleRunExpanded = (id: number) => {
    setExpandedRunIds((prev) => ({ ...prev, [id]: !prev[id] }));
  };

  const handleCopyPromptText = async (label: string, text?: string) => {
    if (!text) return;
    try {
      await navigator.clipboard.writeText(text);
      toast.success(`已复制 ${label}`);
    } catch {
      toast.error('复制失败，请检查浏览器剪贴板权限');
    }
  };

  return (
    <div className="ui-card overflow-hidden">
      <div className="px-6 py-4 border-b border-[#E2E8F0] dark:border-[#222B3C] flex items-start justify-between gap-4 flex-wrap">
        <div className="flex items-start gap-3">
          <div className="w-9 h-9 rounded-xl bg-indigo-50 dark:bg-indigo-950/45 text-indigo-600 dark:text-indigo-400 flex items-center justify-center shrink-0">
            <ScrollText className="w-4 h-4" />
          </div>
          <div>
            <div className="flex items-center gap-2 flex-wrap">
              <h2 className="text-[14.5px] font-semibold text-[#0F172A] dark:text-white">
                AI 运行与工具调用审计轨迹（Append-only Logs）
              </h2>
              <Badge variant="neutral">{runs.length} 条记录</Badge>
            </div>
            <p className="text-xs text-[#64748B] dark:text-[#94A3B8] mt-0.5 leading-relaxed">
              透明记录对外客户自动回复、转人工决策及内部 Copilot 查数/代发链路，支持查看完整发送提示词快照。
            </p>
          </div>
        </div>

        <div className="flex items-center gap-2.5 flex-wrap shrink-0">
          <SegmentedTabs
            size="sm"
            value={profileFilter}
            onChange={onChangeProfileFilter}
            options={[
              { value: 'all', label: '全部记录' },
              { value: 'customer_auto_reply', label: '对外自动回复' },
              { value: 'internal_copilot', label: '内部助理' },
            ]}
          />
          <button
            type="button"
            onClick={onRefresh}
            disabled={loading}
            className="ui-btn-secondary h-8 px-2.5 text-xs"
          >
            <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />
            <span>刷新轨迹</span>
          </button>
        </div>
      </div>

      <div className="divide-y divide-[#E2E8F0] dark:divide-[#222B3C]">
        {loading && runs.length === 0 ? (
          <div className="p-8 text-center text-xs text-[#64748B]">
            正在加载 AI 运行审计记录...
          </div>
        ) : runs.length === 0 ? (
          <div className="p-8 text-center text-xs text-[#64748B]">
            暂无 AI 运行审计记录
          </div>
        ) : (
          runs.map((run) => {
            const isExpanded = Boolean(expandedRunIds[run.id]);
            const hasPromptSnapshot = Boolean(
              run.system_prompt?.trim() || run.user_prompt?.trim()
            );
            return (
              <div key={run.id} className="px-6 py-3.5 text-xs space-y-1.5">
                <div className="flex items-center justify-between gap-2 flex-wrap">
                  <div className="flex items-center gap-2">
                    <Badge
                      variant={run.profile === 'customer_auto_reply' ? 'emerald' : 'blue'}
                    >
                      {run.profile === 'customer_auto_reply'
                        ? '对外自动回复'
                        : '内部助理 Copilot'}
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
                      onClick={() => toggleRunExpanded(run.id)}
                      className="inline-flex items-center gap-1 px-2 py-0.5 rounded-md text-[11px] font-medium bg-[#F1F5F9] dark:bg-[#161F30] text-[#334155] dark:text-[#CBD5E1] hover:text-[#2563EB] dark:hover:text-[#60A5FA] transition-colors"
                    >
                      {isExpanded ? (
                        <>
                          <ChevronUp className="w-3 h-3" />
                          <span>收起详情</span>
                        </>
                      ) : (
                        <>
                          <ChevronDown className="w-3 h-3" />
                          <span>查看完整提示词</span>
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

                {isExpanded && (
                  <div className="mt-2.5 p-3 rounded-xl bg-[#F8FAFC] dark:bg-[#0B0F19] border border-[#E2E8F0] dark:border-[#222B3C] space-y-3">
                    {hasPromptSnapshot ? (
                      <>
                        {run.system_prompt && (
                          <div className="space-y-1">
                            <div className="flex items-center justify-between gap-2">
                              <span className="text-[11px] font-semibold text-[#334155] dark:text-[#CBD5E1]">
                                System Prompt（实际发送系统提示词）
                              </span>
                              <button
                                type="button"
                                onClick={() =>
                                  handleCopyPromptText('System Prompt', run.system_prompt)
                                }
                                className="inline-flex items-center gap-1 text-[11px] text-[#2563EB] hover:underline"
                              >
                                <Copy className="w-3 h-3" />
                                <span>复制</span>
                              </button>
                            </div>
                            <pre className="p-2.5 rounded-lg bg-white dark:bg-[#121826] border border-[#E2E8F0] dark:border-[#222B3C] font-mono text-[11px] leading-relaxed text-[#0F172A] dark:text-[#E2E8F0] whitespace-pre-wrap break-words max-h-[260px] overflow-y-auto">
                              {run.system_prompt}
                            </pre>
                          </div>
                        )}

                        {run.user_prompt && (
                          <div className="space-y-1">
                            <div className="flex items-center justify-between gap-2">
                              <span className="text-[11px] font-semibold text-[#334155] dark:text-[#CBD5E1]">
                                User Prompt（实际发送上下文与消息）
                              </span>
                              <button
                                type="button"
                                onClick={() =>
                                  handleCopyPromptText('User Prompt', run.user_prompt)
                                }
                                className="inline-flex items-center gap-1 text-[11px] text-[#2563EB] hover:underline"
                              >
                                <Copy className="w-3 h-3" />
                                <span>复制</span>
                              </button>
                            </div>
                            <pre className="p-2.5 rounded-lg bg-white dark:bg-[#121826] border border-[#E2E8F0] dark:border-[#222B3C] font-mono text-[11px] leading-relaxed text-[#0F172A] dark:text-[#E2E8F0] whitespace-pre-wrap break-words max-h-[220px] overflow-y-auto">
                              {run.user_prompt}
                            </pre>
                          </div>
                        )}
                      </>
                    ) : (
                      <div className="text-[11px] text-[#64748B] dark:text-[#94A3B8] space-y-1.5">
                        <p>
                          该条记录为免 Key 内置演示或旧版历史记录，未保存完整 Prompt 快照。
                        </p>
                        <div className="text-[#334155] dark:text-[#CBD5E1] whitespace-pre-wrap break-words">
                          <span className="font-medium">完整输入摘要：</span>
                          {run.input_summary}
                        </div>
                      </div>
                    )}

                    <div className="space-y-1">
                      <span className="text-[11px] font-semibold text-[#334155] dark:text-[#CBD5E1]">
                        模型输出摘要
                      </span>
                      <pre className="p-2.5 rounded-lg bg-white dark:bg-[#121826] border border-[#E2E8F0] dark:border-[#222B3C] font-mono text-[11px] leading-relaxed text-[#334155] dark:text-[#CBD5E1] whitespace-pre-wrap break-words max-h-[160px] overflow-y-auto">
                        {run.output_summary}
                      </pre>
                    </div>

                    {run.tool_calls_json && (
                      <div className="space-y-1">
                        <span className="text-[11px] font-semibold text-[#334155] dark:text-[#CBD5E1]">
                          工具调用轨迹 (tool_calls_json)
                        </span>
                        <pre className="p-2.5 rounded-lg bg-white dark:bg-[#121826] border border-[#E2E8F0] dark:border-[#222B3C] font-mono text-[11px] leading-relaxed text-[#475569] dark:text-[#94A3B8] whitespace-pre-wrap break-words max-h-[160px] overflow-y-auto">
                          {run.tool_calls_json}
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
  );
};
