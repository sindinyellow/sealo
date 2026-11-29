import React from 'react';
import { RotateCcw, Save, Shield } from 'lucide-react';
import { Badge, Switch } from '../ui/Primitives';

interface WorkspaceSecuritySectionProps {
  companyName: string;
  onChangeCompanyName: (val: string) => void;
  maskContact: boolean;
  onChangeMaskContact: (val: boolean) => void;
  dirty: boolean;
  saving: boolean;
  onReset: () => void;
  onSave: () => void;
}

export const WorkspaceSecuritySection: React.FC<WorkspaceSecuritySectionProps> = ({
  companyName,
  onChangeCompanyName,
  maskContact,
  onChangeMaskContact,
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
          <div className="w-9 h-9 rounded-xl bg-emerald-50 dark:bg-emerald-950/50 text-emerald-600 dark:text-emerald-400 flex items-center justify-center shrink-0">
            <Shield className="w-4 h-4" />
          </div>
          <div>
            <div className="flex items-center gap-2 flex-wrap">
              <h2 className="text-[14.5px] font-semibold text-[#0F172A] dark:text-white">
                企业空间与客户联系方式脱敏
              </h2>
              <Badge variant={maskContact ? 'emerald' : 'neutral'} dot>
                {maskContact ? '已开启脱敏' : '未开启脱敏'}
              </Badge>
              {dirty && (
                <Badge variant="amber" dot>
                  未保存修改
                </Badge>
              )}
            </div>
            <p className="text-xs text-[#64748B] dark:text-[#94A3B8] mt-0.5 leading-relaxed">
              保存后对全团队在线坐席即时生效，配合 Sealo Shield 风控盾全面防范客户资产私加飞单。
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
            <span>{saving ? '保存中...' : '保存安全设置'}</span>
          </button>
        </div>
      </div>

      <div className="divide-y divide-[#E2E8F0] dark:divide-[#222B3C]">
        <div className="p-6 space-y-1.5">
          <label className="block text-xs font-medium text-[#334155] dark:text-[#CBD5E1]">
            企业工作空间名称
          </label>
          <input
            type="text"
            value={companyName}
            onChange={(e) => onChangeCompanyName(e.target.value)}
            placeholder="输入企业工作空间名称"
            className="w-full max-w-md ui-input"
          />
          <p className="text-[11.5px] text-[#64748B] dark:text-[#94A3B8]">
            展示于工作台左上角品牌卡片，并同步注入对外 AI 客服系统提示词的{' '}
            <code className="font-mono">{'{{company_name}}'}</code> 占位符。
          </p>
        </div>

        <div className="p-6 flex items-center justify-between gap-6">
          <div className="space-y-1">
            <div className="text-[14px] font-semibold text-[#0F172A] dark:text-white">
              向一线业务坐席隐藏客户真实手机号与邮箱
            </div>
            <p className="text-xs text-[#64748B] dark:text-[#94A3B8] leading-relaxed">
              开启后普通业务员界面中的客户手机号、邮箱、聊天正文及译文联系方式将自动执行星号动态脱敏（例如{' '}
              <code className="font-mono">+55 11 ****-7788</code>），配合主手机归公彻底杜绝私加飞单。
            </p>
          </div>
          <Switch
            checked={maskContact}
            onChange={onChangeMaskContact}
            label="客户联系方式动态脱敏"
          />
        </div>
      </div>
    </form>
  );
};
