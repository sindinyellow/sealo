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
      <div className="px-6 py-4 border-b border-border flex items-start justify-between gap-4 flex-wrap">
        <div className="flex items-start gap-3">
          <div className="w-9 h-9 rounded-xl bg-accent text-primary flex items-center justify-center shrink-0">
            <ScrollText className="w-4 h-4" />
          </div>
          <div>
            <div className="flex items-center gap-2 flex-wrap">
              <h2 className="font-serif text-[19px] leading-tight tracking-[-0.01em] font-normal text-foreground">
                AI 运行与工具调用审计轨迹（Append-only Logs）
              </h2>
              <Badge variant="neutral">{runs.length} 条记录</Badge>
            </div>
            <p className="text-xs text-muted-foreground mt-0.5 leading-relaxed">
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

      <div className="divide-y divide-border">
        {loading && runs.length === 0 ? (
          <div className="p-8 text-center text-xs text-muted-foreground">
            正在加载 AI 运行审计记录...
          </div>
        ) : runs.length === 0 ? (
          <div className="p-8 text-center text-xs text-muted-foreground">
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
                    <span className="font-mono text-[11px] text-muted-foreground">
                      {run.model_name} · {run.duration_ms}ms
                    </span>
                  </div>
                  <div className="flex items-center gap-2.5">
                    <span className="text-[11px] text-muted-soft">
                      {new Date(run.created_at).toLocaleString()}
                    </span>
                    <button
                      type="button"
                      onClick={() => toggleRunExpanded(run.id)}
                      className="inline-flex items-center gap-1 px-2 py-0.5 rounded-md text-[11px] font-medium bg-secondary text-body hover:text-primary transition-colors"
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
                <div className="text-body truncate">
                  <span className="font-medium">输入：</span>
                  {run.input_summary}
                </div>
                <div className="text-muted-foreground truncate">
                  <span className="font-medium">输出：</span>
                  {run.output_summary}
                </div>

                {isExpanded && (
                  <div className="mt-2.5 p-3 rounded-xl bg-secondary border border-border space-y-3">
                    {hasPromptSnapshot ? (
                      <>
                        {run.system_prompt && (
                          <div className="space-y-1">
                            <div className="flex items-center justify-between gap-2">
                              <span className="text-[11px] font-semibold text-body">
                                System Prompt（实际发送系统提示词）
                              </span>
                              <button
                                type="button"
                                onClick={() =>
                                  handleCopyPromptText('System Prompt', run.system_prompt)
                                }
                                className="inline-flex items-center gap-1 text-[11px] text-primary hover:underline"
                              >
                                <Copy className="w-3 h-3" />
                                <span>复制</span>
                              </button>
                            </div>
                            <pre className="p-2.5 rounded-lg bg-background border border-border font-mono text-[11px] leading-relaxed text-foreground whitespace-pre-wrap break-words max-h-[260px] overflow-y-auto">
                              {run.system_prompt}
                            </pre>
                          </div>
                        )}

                        {run.user_prompt && (
                          <div className="space-y-1">
                            <div className="flex items-center justify-between gap-2">
                              <span className="text-[11px] font-semibold text-body">
                                User Prompt（实际发送上下文与消息）
                              </span>
                              <button
                                type="button"
                                onClick={() =>
                                  handleCopyPromptText('User Prompt', run.user_prompt)
                                }
                                className="inline-flex items-center gap-1 text-[11px] text-primary hover:underline"
                              >
                                <Copy className="w-3 h-3" />
                                <span>复制</span>
                              </button>
                            </div>
                            <pre className="p-2.5 rounded-lg bg-background border border-border font-mono text-[11px] leading-relaxed text-foreground whitespace-pre-wrap break-words max-h-[220px] overflow-y-auto">
                              {run.user_prompt}
                            </pre>
                          </div>
                        )}
                      </>
                    ) : (
                      <div className="text-[11px] text-muted-foreground space-y-1.5">
                        <p>
                          该条记录为免 Key 内置演示或旧版历史记录，未保存完整 Prompt 快照。
                        </p>
                        <div className="text-body whitespace-pre-wrap break-words">
                          <span className="font-medium">完整输入摘要：</span>
                          {run.input_summary}
                        </div>
                      </div>
                    )}

                    <div className="space-y-1">
                      <span className="text-[11px] font-semibold text-body">
                        模型输出摘要
                      </span>
                      <pre className="p-2.5 rounded-lg bg-background border border-border font-mono text-[11px] leading-relaxed text-body whitespace-pre-wrap break-words max-h-[160px] overflow-y-auto">
                        {run.output_summary}
                      </pre>
                    </div>

                    {run.tool_calls_json && (
                      <div className="space-y-1">
                        <span className="text-[11px] font-semibold text-body">
                          工具调用轨迹 (tool_calls_json)
                        </span>
                        <pre className="p-2.5 rounded-lg bg-background border border-border font-mono text-[11px] leading-relaxed text-body whitespace-pre-wrap break-words max-h-[160px] overflow-y-auto">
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
