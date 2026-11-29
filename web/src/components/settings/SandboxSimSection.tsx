import React, { useState } from 'react';
import { AlertTriangle, FlaskConical, RotateCcw, Save, Trash2 } from 'lucide-react';
import { Badge, Modal, Switch } from '../ui/Primitives';

interface SandboxSimSectionProps {
  enableSandboxSim: boolean;
  onChangeEnableSandboxSim: (val: boolean) => void;
  simChannelCount: number;
  dirty: boolean;
  saving: boolean;
  purgingSim: boolean;
  onReset: () => void;
  onSave: () => void;
  onPurgeSim: () => Promise<boolean>;
}

export const SandboxSimSection: React.FC<SandboxSimSectionProps> = ({
  enableSandboxSim,
  onChangeEnableSandboxSim,
  simChannelCount,
  dirty,
  saving,
  purgingSim,
  onReset,
  onSave,
  onPurgeSim,
}) => {
  const [confirmPurgeOpen, setConfirmPurgeOpen] = useState(false);

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    onSave();
  };

  const handleConfirmPurge = async () => {
    const ok = await onPurgeSim();
    if (ok) {
      setConfirmPurgeOpen(false);
    }
  };

  return (
    <div className="space-y-5">
      <form onSubmit={handleSubmit} className="ui-card overflow-hidden">
        <div className="px-6 py-4 border-b border-[#E2E8F0] dark:border-[#222B3C] flex items-start justify-between flex-wrap gap-4">
          <div className="flex items-start gap-3">
            <div className="w-9 h-9 rounded-xl bg-amber-50 dark:bg-amber-950/50 text-amber-600 dark:text-amber-400 flex items-center justify-center shrink-0">
              <FlaskConical className="w-4 h-4" />
            </div>
            <div>
              <div className="flex items-center gap-2 flex-wrap">
                <h2 className="text-[14.5px] font-semibold text-[#0F172A] dark:text-white">
                  演练沙盘与模拟通道（体验 / 测试模式）
                </h2>
                <Badge variant={enableSandboxSim ? 'blue' : 'neutral'} dot>
                  {enableSandboxSim ? '已开启' : '默认关闭'}
                </Badge>
                {dirty && (
                  <Badge variant="amber" dot>
                    未保存修改
                  </Badge>
                )}
              </div>
              <p className="text-xs text-[#64748B] dark:text-[#94A3B8] mt-0.5 leading-relaxed">
                控制演示环境中的演练沙盘入口及模拟通道可见性，不影响真实扫码与官方 API 消息通道。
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
              <span>{saving ? '保存中...' : '保存沙盘配置'}</span>
            </button>
          </div>
        </div>

        <div className="p-6 flex items-center justify-between gap-6">
          <div className="space-y-1">
            <div className="text-[14px] font-semibold text-[#0F172A] dark:text-white">
              启用演练沙盘与模拟通道（体验 / 测试模式）
            </div>
            <p className="text-xs text-[#64748B] dark:text-[#94A3B8] leading-relaxed">
              默认关闭。开启并保存后才显示「演练沙盘」入口及「模拟·官网总机主号 / 模拟·业务员绑定私号」测试号；关闭时这些模拟通道将从发信下拉框与通道列表中全面屏蔽隐藏。
            </p>
          </div>
          <Switch
            checked={enableSandboxSim}
            onChange={onChangeEnableSandboxSim}
            label="启用演练沙盘与模拟通道"
          />
        </div>
      </form>

      <div className="ui-card overflow-hidden">
        <div className="p-6 flex items-center justify-between flex-wrap gap-4">
          <div className="space-y-1 max-w-2xl">
            <div className="text-[13.5px] font-semibold text-[#0F172A] dark:text-white flex items-center gap-2 flex-wrap">
              <span>历史模拟通道与测试会话清理</span>
              {simChannelCount > 0 ? (
                <Badge variant="amber">
                  检测到 {simChannelCount} 个历史模拟通道（未开启配置时已自动屏蔽隐藏）
                </Badge>
              ) : (
                <Badge variant="emerald">当前无模拟残留</Badge>
              )}
            </div>
            <p className="text-xs text-[#64748B] dark:text-[#94A3B8] leading-relaxed">
              若此前曾测试过演练沙盘并生成「模拟·官网总机主号 / 模拟·业务员绑定私号」及模拟买家测试会话，可一键彻底从数据库删除，真实扫码/API 通道与真实客户不受任何影响。
            </p>
          </div>
          <button
            type="button"
            disabled={simChannelCount === 0 || purgingSim}
            onClick={() => setConfirmPurgeOpen(true)}
            className="ui-btn-secondary h-9 px-3.5 text-xs text-rose-600 border-rose-200 hover:bg-rose-50 dark:border-rose-900/60 dark:hover:bg-rose-950/30 disabled:opacity-45 shrink-0"
          >
            <Trash2 className="w-3.5 h-3.5" />
            <span>一键清理模拟通道与测试会话</span>
          </button>
        </div>
      </div>

      <Modal
        open={confirmPurgeOpen}
        onClose={() => !purgingSim && setConfirmPurgeOpen(false)}
        title="确认清理模拟通道与测试会话"
        subtitle="仅删除沙盘演练生成的模拟通道、模拟买家会话及模拟风控记录，不会影响真实通道与真实客户"
      >
        <div className="space-y-4">
          <div className="p-3.5 rounded-xl bg-amber-50/80 dark:bg-amber-950/30 border border-amber-200 dark:border-amber-900/60 flex items-start gap-2.5 text-xs text-amber-800 dark:text-amber-300 leading-relaxed">
            <AlertTriangle className="w-4 h-4 shrink-0 mt-0.5 text-amber-600" />
            <span>
              即将永久移除 {simChannelCount} 个沙盘模拟通道（如「模拟·官网总机主号」「模拟·业务员绑定私号」）及其独占生成的模拟测试客户会话与告警记录。
            </span>
          </div>
          <div className="flex items-center justify-end gap-2.5">
            <button
              type="button"
              disabled={purgingSim}
              onClick={() => setConfirmPurgeOpen(false)}
              className="ui-btn-secondary"
            >
              取消
            </button>
            <button
              type="button"
              disabled={purgingSim}
              onClick={handleConfirmPurge}
              className="ui-btn-primary !bg-rose-600 hover:!bg-rose-700"
            >
              <Trash2 className="w-3.5 h-3.5" />
              <span>{purgingSim ? '正在清理...' : '确认彻底清理'}</span>
            </button>
          </div>
        </div>
      </Modal>
    </div>
  );
};
