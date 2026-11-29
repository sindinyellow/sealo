import React from 'react';
import { RotateCcw, Save, Sparkles } from 'lucide-react';
import { Badge, SelectField, Switch } from '../ui/Primitives';

interface TranslationLlmSectionProps {
  translateMode: 'preview' | 'direct';
  onChangeTranslateMode: (val: 'preview' | 'direct') => void;
  aiEnabled: boolean;
  onChangeAiEnabled: (val: boolean) => void;
  aiBaseUrl: string;
  onChangeAiBaseUrl: (val: string) => void;
  aiModel: string;
  onChangeAiModel: (val: string) => void;
  aiKey: string;
  onChangeAiKey: (val: string) => void;
  dirty: boolean;
  saving: boolean;
  onReset: () => void;
  onSave: () => void;
}

export const TranslationLlmSection: React.FC<TranslationLlmSectionProps> = ({
  translateMode,
  onChangeTranslateMode,
  aiEnabled,
  onChangeAiEnabled,
  aiBaseUrl,
  onChangeAiBaseUrl,
  aiModel,
  onChangeAiModel,
  aiKey,
  onChangeAiKey,
  dirty,
  saving,
  onReset,
  onSave,
}) => {
  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    onSave();
  };

  return (
    <form onSubmit={handleSubmit} className="ui-card overflow-hidden">
      <div className="px-6 py-4 border-b border-[#E2E8F0] dark:border-[#222B3C] flex items-start justify-between flex-wrap gap-4">
        <div className="flex items-start gap-3">
          <div className="w-9 h-9 rounded-xl bg-[#EFF6FF] dark:bg-[#1E3A8A]/40 text-[#2563EB] dark:text-[#60A5FA] flex items-center justify-center shrink-0">
            <Sparkles className="w-4 h-4" />
          </div>
          <div>
            <div className="flex items-center gap-2 flex-wrap">
              <h2 className="text-[14.5px] font-semibold text-[#0F172A] dark:text-white">
                出站翻译交互与大模型接口
              </h2>
              <Badge variant={aiEnabled ? 'blue' : 'neutral'} dot>
                {aiEnabled ? 'AI 互译已启用' : 'AI 互译已停用'}
              </Badge>
              {dirty && (
                <Badge variant="amber" dot>
                  未保存修改
                </Badge>
              )}
            </div>
            <p className="text-xs text-[#64748B] dark:text-[#94A3B8] mt-0.5 leading-relaxed">
              配置统一收件箱的默认出站翻译交互模式，以及兼容 OpenAI / DeepSeek 协议的底层大模型服务接口。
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
            <span>{saving ? '保存中...' : '保存翻译配置'}</span>
          </button>
        </div>
      </div>

      <div className="divide-y divide-[#E2E8F0] dark:divide-[#222B3C]">
        <div className="p-6 flex items-center justify-between flex-wrap gap-4">
          <div className="space-y-1">
            <div className="text-[14px] font-semibold text-[#0F172A] dark:text-white">
              收件箱默认出站翻译交互模式
            </div>
            <p className="text-xs text-[#64748B] dark:text-[#94A3B8]">
              大额报价与合同沟通建议选择「发前预览译文」，确保数字与交期零误译。
            </p>
          </div>
          <div className="w-60">
            <SelectField
              value={translateMode}
              onChange={(e) => onChangeTranslateMode(e.target.value as 'preview' | 'direct')}
            >
              <option value="preview">发前预览译文核对（推荐）</option>
              <option value="direct">回车直接静默翻译秒发</option>
            </SelectField>
          </div>
        </div>

        <div className="p-6 space-y-4">
          <div className="flex items-center justify-between gap-4">
            <div className="space-y-0.5">
              <div className="text-[14px] font-semibold text-[#0F172A] dark:text-white">
                AI 双向实时翻译接口（兼容 OpenAI / DeepSeek 协议）
              </div>
              <p className="text-xs text-[#64748B] dark:text-[#94A3B8]">
                未填写 API Key 时默认使用内置外贸演示引擎；填入真实密钥后自动切换大模型实时互译，并同时供 AI 自动回复与业务助理调用。
              </p>
            </div>
            <Switch checked={aiEnabled} onChange={onChangeAiEnabled} label="启用 AI 双向翻译" />
          </div>

          <div className="grid grid-cols-1 md:grid-cols-3 gap-4 pt-1">
            <div className="space-y-1.5">
              <label className="block text-xs font-medium text-[#334155] dark:text-[#CBD5E1]">
                接口地址 (Base URL)
              </label>
              <input
                type="text"
                value={aiBaseUrl}
                onChange={(e) => onChangeAiBaseUrl(e.target.value)}
                placeholder="https://api.deepseek.com/v1"
                className="w-full ui-input font-mono text-xs"
              />
            </div>
            <div className="space-y-1.5">
              <label className="block text-xs font-medium text-[#334155] dark:text-[#CBD5E1]">
                模型名称 (Model)
              </label>
              <input
                type="text"
                value={aiModel}
                onChange={(e) => onChangeAiModel(e.target.value)}
                placeholder="deepseek-chat"
                className="w-full ui-input font-mono text-xs"
              />
            </div>
            <div className="space-y-1.5">
              <label className="block text-xs font-medium text-[#334155] dark:text-[#CBD5E1]">
                API Key（选填）
              </label>
              <input
                type="password"
                autoComplete="off"
                value={aiKey}
                onChange={(e) => onChangeAiKey(e.target.value)}
                placeholder="sk-...（留空使用内置演示互译）"
                className="w-full ui-input font-mono text-xs"
              />
            </div>
          </div>
        </div>
      </div>
    </form>
  );
};
