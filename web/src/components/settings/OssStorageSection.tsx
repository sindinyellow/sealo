import React from 'react';
import {
  AlertTriangle,
  CheckCircle2,
  HardDrive,
  RefreshCw,
  RotateCcw,
  Save,
} from 'lucide-react';
import { Badge, Switch } from '../ui/Primitives';
import { OSSDraftState } from './types';

interface OssStorageSectionProps {
  draft: OSSDraftState;
  onChangeField: <K extends keyof OSSDraftState>(field: K, value: OSSDraftState[K]) => void;
  ossActive: boolean;
  ossSource: 'database' | 'env' | 'none';
  ossHasSecret: boolean;
  ossSecretPreview: string;
  dirty: boolean;
  saving: boolean;
  testing: boolean;
  clearingSecret: boolean;
  testResult: { ok: boolean; message: string } | null;
  onReset: () => void;
  onSave: () => void;
  onTest: () => void;
  onClearSecret: () => void;
}

export const OssStorageSection: React.FC<OssStorageSectionProps> = ({
  draft,
  onChangeField,
  ossActive,
  ossSource,
  ossHasSecret,
  ossSecretPreview,
  dirty,
  saving,
  testing,
  clearingSecret,
  testResult,
  onReset,
  onSave,
  onTest,
  onClearSecret,
}) => {
  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    onSave();
  };

  return (
    <form onSubmit={handleSubmit} className="ui-card overflow-hidden">
      <div className="px-6 py-4 border-b border-[#E2E8F0] dark:border-[#222B3C] flex items-center justify-between gap-4 flex-wrap">
        <div className="flex items-start gap-3">
          <div className="w-9 h-9 rounded-xl bg-blue-50 dark:bg-blue-950/50 text-[#2563EB] dark:text-blue-400 flex items-center justify-center shrink-0">
            <HardDrive className="w-4 h-4" />
          </div>
          <div>
            <div className="flex items-center gap-2 flex-wrap">
              <h2 className="text-[14.5px] font-semibold text-[#0F172A] dark:text-white">
                媒体与附件云存储（阿里云 OSS）
              </h2>
              <Badge variant={ossActive ? 'emerald' : 'neutral'} dot>
                {ossActive ? '已启用 · 阿里云 OSS' : '未启用 · 本地磁盘 (data/media)'}
              </Badge>
              {ossSource === 'env' && <Badge variant="blue">环境变量兜底</Badge>}
              {dirty && (
                <Badge variant="amber" dot>
                  未保存修改
                </Badge>
              )}
            </div>
            <p className="text-xs text-[#64748B] dark:text-[#94A3B8] mt-0.5 leading-relaxed">
              统一归档收发图片、视频、音频、文档附件及客户/成员头像；推荐使用私有 Bucket，经后端鉴权后 302 预签名跳转。
            </p>
          </div>
        </div>
        <Switch
          checked={draft.enabled}
          onChange={(next) => onChangeField('enabled', next)}
          label="启用阿里云 OSS 云存储"
        />
      </div>

      <div className="p-6 space-y-4">
        <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
          <div className="space-y-1.5">
            <label className="block text-xs font-medium text-[#334155] dark:text-[#CBD5E1]">
              Endpoint（地域节点）
            </label>
            <input
              type="text"
              value={draft.endpoint}
              onChange={(e) => onChangeField('endpoint', e.target.value)}
              placeholder="oss-cn-hangzhou.aliyuncs.com"
              className="w-full ui-input font-mono text-xs"
            />
          </div>
          <div className="space-y-1.5">
            <label className="block text-xs font-medium text-[#334155] dark:text-[#CBD5E1]">
              Bucket 名称（建议设为私有读写）
            </label>
            <input
              type="text"
              value={draft.bucket}
              onChange={(e) => onChangeField('bucket', e.target.value)}
              placeholder="sealo-media-prod"
              className="w-full ui-input font-mono text-xs"
            />
          </div>
        </div>

        <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
          <div className="space-y-1.5">
            <label className="block text-xs font-medium text-[#334155] dark:text-[#CBD5E1]">
              AccessKey ID
            </label>
            <input
              type="text"
              value={draft.accessKeyId}
              onChange={(e) => onChangeField('accessKeyId', e.target.value)}
              placeholder="LTAI5t..."
              className="w-full ui-input font-mono text-xs"
            />
          </div>
          <div className="space-y-1.5">
            <div className="flex items-center justify-between gap-2">
              <label className="block text-xs font-medium text-[#334155] dark:text-[#CBD5E1]">
                AccessKey Secret
              </label>
              {ossHasSecret && (
                <button
                  type="button"
                  onClick={onClearSecret}
                  disabled={clearingSecret || saving}
                  className="text-[11px] font-medium text-rose-600 dark:text-rose-400 hover:underline disabled:opacity-50"
                >
                  {clearingSecret
                    ? '清除中...'
                    : `清除已存密钥 (${ossSecretPreview || '****'})`}
                </button>
              )}
            </div>
            <input
              type="password"
              autoComplete="off"
              value={draft.accessKeySecret}
              onChange={(e) => onChangeField('accessKeySecret', e.target.value)}
              placeholder={
                ossHasSecret
                  ? `已保存 (${ossSecretPreview || '****'})，留空保持不变`
                  : '填写 AccessKey Secret（保存后仅脱敏预览）'
              }
              className="w-full ui-input font-mono text-xs"
            />
          </div>
        </div>

        <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
          <div className="space-y-1.5">
            <label className="block text-xs font-medium text-[#334155] dark:text-[#CBD5E1]">
              存储目录前缀 (Prefix)
            </label>
            <input
              type="text"
              value={draft.prefix}
              onChange={(e) => onChangeField('prefix', e.target.value)}
              placeholder="sealo/media"
              className="w-full ui-input font-mono text-xs"
            />
          </div>
          <div className="space-y-1.5">
            <label className="block text-xs font-medium text-[#334155] dark:text-[#CBD5E1]">
              预签名直链有效期（秒，范围 300~86400）
            </label>
            <input
              type="number"
              min={300}
              max={86400}
              value={draft.signTtl}
              onChange={(e) => onChangeField('signTtl', e.target.value)}
              placeholder="3600"
              className="w-full ui-input font-mono text-xs"
            />
          </div>
        </div>

        <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
          <div className="space-y-1.5">
            <label className="block text-xs font-medium text-[#334155] dark:text-[#CBD5E1]">
              ECS 内网上传 Endpoint（选填）
            </label>
            <input
              type="text"
              value={draft.internalEndpoint}
              onChange={(e) => onChangeField('internalEndpoint', e.target.value)}
              placeholder="oss-cn-hangzhou-internal.aliyuncs.com（同地域免流量费）"
              className="w-full ui-input font-mono text-xs"
            />
          </div>
          <div className="space-y-1.5">
            <label className="block text-xs font-medium text-[#334155] dark:text-[#CBD5E1]">
              自定义域名 / CDN（选填）
            </label>
            <input
              type="text"
              value={draft.customDomain}
              onChange={(e) => onChangeField('customDomain', e.target.value)}
              placeholder="https://media.yourcompany.com"
              className="w-full ui-input font-mono text-xs"
            />
          </div>
        </div>

        <p className="text-[11.5px] text-[#64748B] dark:text-[#94A3B8] leading-relaxed">
          容灾保障：若未启用 OSS 或云端上传瞬时超时，系统将自动降级写入本地{' '}
          <code className="font-mono">data/media</code>{' '}
          目录确保客户媒体零丢失；历史本地文件与云端新文件可同时正常访问。
        </p>

        {testResult && (
          <div
            className={`p-3 rounded-xl border text-xs flex items-start gap-2 leading-relaxed ${
              testResult.ok
                ? 'bg-emerald-50/80 dark:bg-emerald-950/30 border-emerald-200 dark:border-emerald-900/60 text-emerald-800 dark:text-emerald-300'
                : 'bg-rose-50/80 dark:bg-rose-950/30 border-rose-200 dark:border-rose-900/60 text-rose-800 dark:text-rose-300'
            }`}
          >
            {testResult.ok ? (
              <CheckCircle2 className="w-4 h-4 shrink-0 mt-0.5 text-emerald-600 dark:text-emerald-400" />
            ) : (
              <AlertTriangle className="w-4 h-4 shrink-0 mt-0.5 text-rose-600 dark:text-rose-400" />
            )}
            <span>{testResult.message}</span>
          </div>
        )}
      </div>

      <div className="px-6 py-4 bg-[#F8FAFC] dark:bg-[#0F1522] border-t border-[#E2E8F0] dark:border-[#222B3C] flex items-center justify-end gap-2.5 flex-wrap">
        {dirty && (
          <button
            type="button"
            disabled={saving || testing}
            onClick={onReset}
            className="h-[34px] px-3 rounded-lg text-xs font-medium text-[#64748B] hover:text-[#0F172A] dark:hover:text-white inline-flex items-center gap-1.5 transition-colors disabled:opacity-50"
          >
            <RotateCcw className="w-3.5 h-3.5" />
            <span>放弃修改</span>
          </button>
        )}
        <button
          type="button"
          onClick={onTest}
          disabled={testing || saving}
          className="ui-btn-secondary"
        >
          <RefreshCw className={`w-3.5 h-3.5 ${testing ? 'animate-spin' : ''}`} />
          <span>{testing ? '正在测试...' : '测试 OSS 连通性'}</span>
        </button>
        <button
          type="submit"
          disabled={saving || testing}
          className="ui-btn-primary"
        >
          <Save className="w-4 h-4" />
          <span>{saving ? '正在保存...' : '保存 OSS 配置'}</span>
        </button>
      </div>
    </form>
  );
};
