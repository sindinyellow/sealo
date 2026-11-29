import React, { useEffect, useState } from 'react';
import {
  ShieldAlert,
  ShieldCheck,
  CheckCircle2,
  FlaskConical,
  Plus,
  Trash2,
  MessageSquarePlus,
  GitMerge,
  Wallet,
  Eye,
  Unplug,
  ShieldBan,
  Play,
  BellRing,
  Send,
  Pencil,
  Loader2,
  AlertCircle,
  KeyRound,
  Globe,
} from 'lucide-react';
import {
  AlertMinSeverity,
  AlertNotifier,
  AlertNotifierProvider,
  apiFetch,
  PaymentWhitelist,
  RiskAlert,
} from '../lib/api';
import { useAppStore } from '../stores/appStore';
import { Badge, Modal, SegmentedTabs, SelectField, StatCard, Switch } from './ui/Primitives';
import { toast } from './ui/Toast';

type ShieldSubTab = 'audit' | 'whitelist' | 'notifiers';

const PROVIDER_META: Record<
  AlertNotifierProvider,
  { label: string; badgeVariant: 'blue' | 'emerald' | 'amber' | 'violet' | 'neutral'; urlPlaceholder: string; urlHint: string }
> = {
  wecom: {
    label: '企业微信机器人',
    badgeVariant: 'emerald',
    urlPlaceholder: 'https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=...',
    urlHint: '在企业微信群 -> 群机器人 -> 复制 Webhook 地址即可秒级接收告警卡片',
  },
  feishu: {
    label: '飞书群机器人',
    badgeVariant: 'blue',
    urlPlaceholder: 'https://open.feishu.cn/open-apis/bot/v2/hook/...',
    urlHint: '支持飞书交互卡片与可选签名校验 Secret（HMAC-SHA256）',
  },
  dingtalk: {
    label: '钉钉群机器人',
    badgeVariant: 'amber',
    urlPlaceholder: 'https://oapi.dingtalk.com/robot/send?access_token=...',
    urlHint: '支持加签（SEC 密钥）或自定义关键字「Sealo / 风控警报」安全策略',
  },
  webhook: {
    label: '自定义 Webhook',
    badgeVariant: 'neutral',
    urlPlaceholder: 'https://your-server.example.com/hooks/sealo-alerts',
    urlHint: '发送标准 JSON 事件体，填写密钥时附带 X-Sealo-Signature-256 签名头',
  },
};

const SEVERITY_LABELS: Record<AlertMinSeverity, string> = {
  critical: '仅最高危 (Critical)',
  high: '高危及以上（推荐）',
  all: '全部风险事件',
};

export const AlertsSimPanel: React.FC = () => {
  const { eventTick, refreshMe, setActiveTab, enableSandboxSim } = useAppStore();
  const [subTab, setSubTab] = useState<ShieldSubTab>('audit');
  const [alerts, setAlerts] = useState<RiskAlert[]>([]);
  const [whitelists, setWhitelists] = useState<PaymentWhitelist[]>([]);
  const [notifiers, setNotifiers] = useState<AlertNotifier[]>([]);

  const [addModalOpen, setAddModalOpen] = useState(false);
  const [sandboxModalOpen, setSandboxModalOpen] = useState(false);
  const [wlCategory, setWlCategory] = useState<PaymentWhitelist['category']>('paypal_email');
  const [wlPattern, setWlPattern] = useState('');
  const [wlLabel, setWlLabel] = useState('');

  const [notifierModalOpen, setNotifierModalOpen] = useState(false);
  const [editingNotifier, setEditingNotifier] = useState<AlertNotifier | null>(null);
  const [nName, setNName] = useState('');
  const [nProvider, setNProvider] = useState<AlertNotifierProvider>('wecom');
  const [nWebhookURL, setNWebhookURL] = useState('');
  const [nSecret, setNSecret] = useState('');
  const [nClearSecret, setNClearSecret] = useState(false);
  const [nProxyURL, setNProxyURL] = useState('');
  const [nMinSeverity, setNMinSeverity] = useState<AlertMinSeverity>('high');
  const [nEnabled, setNEnabled] = useState(true);
  const [savingNotifier, setSavingNotifier] = useState(false);
  const [testingNotifierId, setTestingNotifierId] = useState<number | null>(null);

  const [lastSimBanner, setLastSimBanner] = useState('');
  const [runningAction, setRunningAction] = useState('');

  const loadData = async () => {
    try {
      const [aRes, wRes, nRes] = await Promise.all([
        apiFetch<{ alerts: RiskAlert[] }>('/api/v1/alerts'),
        apiFetch<{ whitelists: PaymentWhitelist[] }>('/api/v1/whitelists'),
        apiFetch<{ notifiers: AlertNotifier[] }>('/api/v1/alert-notifiers'),
      ]);
      setAlerts(aRes.alerts);
      setWhitelists(wRes.whitelists);
      setNotifiers(nRes.notifiers || []);
    } catch {
      // ignore
    }
  };

  useEffect(() => {
    loadData();
  }, [eventTick]);

  const runSim = async (action: string) => {
    setRunningAction(action);
    try {
      const res = await apiFetch<{ message: string }>('/api/v1/sim/scenario', {
        method: 'POST',
        body: JSON.stringify({ action }),
      });
      setLastSimBanner(res.message);
      toast.success(res.message);
      await loadData();
      await refreshMe();
    } catch (err: any) {
      toast.error(err.message || '演练执行失败');
    } finally {
      setRunningAction('');
    }
  };

  const handleResolve = async (id: number) => {
    await apiFetch(`/api/v1/alerts/${id}/resolve`, { method: 'PATCH' });
    toast.success('该风险记录已标记为已核查归档');
    await loadData();
    await refreshMe();
  };

  const handleAddWhitelist = async (e: React.FormEvent) => {
    e.preventDefault();
    try {
      await apiFetch('/api/v1/whitelists', {
        method: 'POST',
        body: JSON.stringify({
          category: wlCategory,
          pattern: wlPattern,
          label: wlLabel,
        }),
      });
      setWlPattern('');
      setWlLabel('');
      setAddModalOpen(false);
      toast.success('官方收款白名单账户已添加');
      await loadData();
    } catch (err: any) {
      toast.error(err.message);
    }
  };

  const handleToggleWhitelist = async (item: PaymentWhitelist, next: boolean) => {
    await apiFetch(`/api/v1/whitelists/${item.id}`, {
      method: 'PATCH',
      body: JSON.stringify({ enabled: next }),
    });
    toast.info(next ? `已启用「${item.label}」` : `已暂停「${item.label}」`);
    await loadData();
  };

  const handleDeleteWhitelist = async (id: number) => {
    await apiFetch(`/api/v1/whitelists/${id}`, { method: 'DELETE' });
    toast.info('已移除该白名单规则');
    await loadData();
  };

  const openCreateNotifier = () => {
    setEditingNotifier(null);
    setNName('');
    setNProvider('wecom');
    setNWebhookURL('');
    setNSecret('');
    setNClearSecret(false);
    setNProxyURL('');
    setNMinSeverity('high');
    setNEnabled(true);
    setNotifierModalOpen(true);
  };

  const openEditNotifier = (item: AlertNotifier) => {
    setEditingNotifier(item);
    setNName(item.name);
    setNProvider(item.provider);
    setNWebhookURL('');
    setNSecret('');
    setNClearSecret(false);
    setNProxyURL(item.proxy_url || '');
    setNMinSeverity(item.min_severity || 'high');
    setNEnabled(item.enabled);
    setNotifierModalOpen(true);
  };

  const handleSaveNotifier = async (e: React.FormEvent) => {
    e.preventDefault();
    setSavingNotifier(true);
    try {
      const payload: Record<string, any> = {
        name: nName.trim(),
        provider: nProvider,
        min_severity: nMinSeverity,
        enabled: nEnabled,
        proxy_url: nProxyURL.trim(),
      };
      if (editingNotifier) {
        if (nWebhookURL.trim()) {
          payload.webhook_url = nWebhookURL.trim();
        }
        if (nClearSecret) {
          payload.secret = '__CLEAR__';
        } else if (nSecret.trim()) {
          payload.secret = nSecret.trim();
        }
        await apiFetch(`/api/v1/alert-notifiers/${editingNotifier.id}`, {
          method: 'PATCH',
          body: JSON.stringify(payload),
        });
        toast.success(`告警推送通道「${nName.trim()}」已更新`);
      } else {
        payload.webhook_url = nWebhookURL.trim();
        payload.secret = nSecret.trim();
        await apiFetch('/api/v1/alert-notifiers', {
          method: 'POST',
          body: JSON.stringify(payload),
        });
        toast.success(`告警推送通道「${nName.trim()}」已添加`);
      }
      setNotifierModalOpen(false);
      await loadData();
    } catch (err: any) {
      toast.error(err.message || '保存告警推送通道失败');
    } finally {
      setSavingNotifier(false);
    }
  };

  const handleToggleNotifier = async (item: AlertNotifier, next: boolean) => {
    try {
      await apiFetch(`/api/v1/alert-notifiers/${item.id}`, {
        method: 'PATCH',
        body: JSON.stringify({ enabled: next }),
      });
      toast.info(next ? `已启用「${item.name}」` : `已暂停「${item.name}」`);
      await loadData();
    } catch (err: any) {
      toast.error(err.message || '更新状态失败');
    }
  };

  const handleDeleteNotifier = async (item: AlertNotifier) => {
    try {
      await apiFetch(`/api/v1/alert-notifiers/${item.id}`, { method: 'DELETE' });
      toast.info(`已删除推送通道「${item.name}」`);
      await loadData();
    } catch (err: any) {
      toast.error(err.message || '删除推送通道失败');
    }
  };

  const handleTestNotifier = async (item: AlertNotifier) => {
    setTestingNotifierId(item.id);
    try {
      const res = await apiFetch<{ message: string; notifier: AlertNotifier }>(
        `/api/v1/alert-notifiers/${item.id}/test`,
        { method: 'POST' }
      );
      toast.success(res.message || `测试告警已成功发送至「${item.name}」`);
      await loadData();
    } catch (err: any) {
      toast.error(err.message || '测试推送失败，请检查地址与签名配置');
      await loadData();
    } finally {
      setTestingNotifierId(null);
    }
  };

  const categoryLabels: Record<PaymentWhitelist['category'], string> = {
    paypal_email: 'PayPal / 企业邮箱',
    bank_account: '对公银行账号 / 尾号',
    domain: '官方结账域名',
    crypto_addr: '官方加密钱包地址',
  };

  const scenarios = [
    {
      seq: '01',
      action: 'inbound_main_pn',
      title: '公共主号海外买家进线',
      desc: '模拟巴西采购商向公司官网主号发信，自动锁定归属源头并按轮询规则派单给坐席。',
      icon: <MessageSquarePlus className="w-4 h-4 text-[#2563EB]" />,
      tint: 'bg-[#EFF6FF] dark:bg-[#1E3A8A]/40',
    },
    {
      seq: '02',
      action: 'cross_channel_lid_merge',
      title: '隐私 LID 跨号无损合流',
      desc: '模拟同一买家继续添加业务员私号（携带匿名 @lid 标识），系统自动归并至同一时间轴。',
      icon: <GitMerge className="w-4 h-4 text-indigo-600 dark:text-indigo-400" />,
      tint: 'bg-indigo-50 dark:bg-indigo-950/50',
    },
    {
      seq: '03',
      action: 'mobile_usdt_alert',
      title: '手机端私发个人 USDT 钱包',
      desc: '模拟业务员绕过电脑端，在手机 App 私发 TRC20 收款地址，1 秒内触发最高危飞单告警。',
      icon: <Wallet className="w-4 h-4 text-rose-600 dark:text-rose-400" />,
      tint: 'bg-rose-50 dark:bg-rose-950/50',
    },
    {
      seq: '04',
      action: 'mobile_send_and_revoke',
      title: '私发个人收款码后秒撤回',
      desc: '模拟业务员手机发送个人 PayPal 后立即点击撤回，验证防撤回黑匣子原话永久固证。',
      icon: <Eye className="w-4 h-4 text-amber-600 dark:text-amber-400" />,
      tint: 'bg-amber-50 dark:bg-amber-950/50',
    },
    {
      seq: '05',
      action: 'device_kicked',
      title: '员工手机端移除关联设备',
      desc: '模拟业务员在手机设置中踢出工作台设备企图脱离监管，立即触发老板端置顶警报。',
      icon: <Unplug className="w-4 h-4 text-rose-600 dark:text-rose-400" />,
      tint: 'bg-rose-50 dark:bg-rose-950/50',
    },
    {
      seq: '06',
      action: 'proxy_circuit_trip',
      title: '住宅代理异常触发硬熔断',
      desc: '模拟专属 Socks5 住宅代理断连，通道立即锁死挂起，严禁回退暴露宿主机原生 IP。',
      icon: <ShieldBan className="w-4 h-4 text-violet-600 dark:text-violet-400" />,
      tint: 'bg-violet-50 dark:bg-violet-950/50',
    },
    {
      seq: '07',
      action: 'wa_group_sync_and_shield',
      title: 'WhatsApp 客户项目群同步与群内防飞单',
      desc: '模拟巴西采购群多名海外成员进线、主私双号同群自动去重，以及员工手机在群内私发 USDT 触发秒级告警。',
      icon: <MessageSquarePlus className="w-4 h-4 text-violet-600 dark:text-violet-400" />,
      tint: 'bg-violet-50 dark:bg-violet-950/50',
    },
  ];

  const openAlerts = alerts.filter((a) => !a.is_resolved).length;
  const activeWhitelists = whitelists.filter((w) => w.enabled).length;
  const activeNotifiers = notifiers.filter((n) => n.enabled).length;

  return (
    <div className="flex-1 flex flex-col h-full overflow-hidden bg-[#F8FAFC] dark:bg-[#0D121D]">
      {/* 顶栏 */}
      <div className="h-[60px] px-7 border-b border-[#E2E8F0] dark:border-[#222B3C] bg-white dark:bg-[#121826] flex items-center justify-between gap-4 shrink-0">
        <div>
          <h1 className="text-[16px] font-semibold text-[#0F172A] dark:text-white">
            Sealo Shield 防飞单风控盾与收款白名单
          </h1>
        </div>

        <div className="flex items-center gap-2.5">
          {enableSandboxSim && (
            <button
              type="button"
              onClick={() => setSandboxModalOpen(true)}
              className="ui-btn-secondary h-8.5 px-3.5 text-xs"
            >
              <FlaskConical className="w-3.5 h-3.5 text-[#2563EB]" />
              <span>演练沙盘</span>
            </button>
          )}
          {subTab === 'notifiers' ? (
            <button
              type="button"
              onClick={openCreateNotifier}
              className="ui-btn-primary h-8.5 px-3.5 text-xs"
            >
              <Plus className="w-3.5 h-3.5" />
              <span>新增外部告警推送</span>
            </button>
          ) : (
            <button
              type="button"
              onClick={() => setAddModalOpen(true)}
              className="ui-btn-primary h-8.5 px-3.5 text-xs"
            >
              <Plus className="w-3.5 h-3.5" />
              <span>新增官方收款账户</span>
            </button>
          )}
        </div>
      </div>

      {/* 主体内容 */}
      <div className="flex-1 overflow-y-auto px-7 py-6">
        <div className="max-w-6xl mx-auto space-y-6">
          {/* 顶部 4 卡核心指标概览 */}
          <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-4">
            <StatCard
              label="待核查高危警报"
              value={openAlerts}
              hint={openAlerts > 0 ? '存在未核查违规或脱管事件' : '当前无未处理风险'}
              tone={openAlerts > 0 ? 'rose' : 'emerald'}
              icon={<ShieldAlert className="w-4 h-4" />}
            />
            <StatCard
              label="累计审计固证"
              value={alerts.length}
              hint="含防撤回与事前阻断记录"
              tone="blue"
              icon={<Eye className="w-4 h-4" />}
            />
            <StatCard
              label="生效收款白名单"
              value={activeWhitelists}
              hint="DHL / FedEx 物流链接默认免误伤"
              tone="emerald"
              icon={<ShieldCheck className="w-4 h-4" />}
            />
            <StatCard
              label="防护内核与实时推送"
              value={activeNotifiers > 0 ? `拦截 + ${activeNotifiers} 路推送` : '实时拦截已开启'}
              hint={
                activeNotifiers > 0
                  ? `已开启 ${activeNotifiers} 个外部机器人实时推送`
                  : '工作台事前阻断 + 1秒审计 · 可配外部推送'
              }
              tone={activeNotifiers > 0 ? 'emerald' : 'blue'}
              icon={<BellRing className="w-4 h-4" />}
            />
          </div>

          {/* 子视图切换器 */}
          <div className="flex items-center justify-between flex-wrap gap-3">
            <SegmentedTabs<ShieldSubTab>
              value={subTab}
              onChange={setSubTab}
              options={[
                { value: 'audit', label: '实时风控审计日志', count: alerts.length },
                { value: 'whitelist', label: '官方收款白名单库', count: whitelists.length },
                { value: 'notifiers', label: '外部实时告警推送', count: notifiers.length },
              ]}
            />
          </div>

          {/* 子视图 1：实时风控审计日志 */}
          {subTab === 'audit' && (
            <div className="space-y-3">
              {alerts.map((al) => (
                <div
                  key={al.id}
                  className={`ui-card p-4 flex items-center justify-between gap-4 transition-opacity ${
                    al.is_resolved ? 'opacity-60' : ''
                  }`}
                >
                  <div className="space-y-1.5 min-w-0">
                    <div className="flex items-center gap-2.5 flex-wrap">
                      <Badge variant={al.severity === 'critical' ? 'rose' : 'amber'} dot>
                        {al.severity === 'critical' ? '最高危飞单 / 脱管警报' : '合规拦截记录'}
                      </Badge>
                      <span className="font-mono text-xs text-[#94A3B8]">
                        {new Date(al.created_at).toLocaleString('zh-CN')}
                      </span>
                    </div>
                    <p className="text-[13.5px] font-medium text-[#0F172A] dark:text-[#F1F5F9] leading-relaxed">
                      {al.summary}
                    </p>
                  </div>

                  {al.is_resolved ? (
                    <Badge variant="emerald">已核查归档</Badge>
                  ) : (
                    <button
                      type="button"
                      onClick={() => handleResolve(al.id)}
                      className="ui-btn-secondary h-8 px-3 text-xs shrink-0"
                    >
                      标记已核查
                    </button>
                  )}
                </div>
              ))}

              {alerts.length === 0 && (
                <div className="ui-card p-14 text-center space-y-3">
                  <div className="w-11 h-11 rounded-2xl bg-emerald-50 dark:bg-emerald-950/40 text-emerald-600 flex items-center justify-center mx-auto">
                    <ShieldCheck className="w-5 h-5" />
                  </div>
                  <div className="space-y-1">
                    <p className="text-sm font-semibold text-[#0F172A] dark:text-white">
                      当前无违规风控记录
                    </p>
                    <p className="text-xs text-[#64748B]">
                      {enableSandboxSim
                        ? '全司外发话术与附件均符合收款白名单合规要求；如需测试拦截效果，可点击右上角「演练沙盘」'
                        : '全司外发话术与附件均符合收款白名单合规要求'}
                    </p>
                  </div>
                </div>
              )}
            </div>
          )}

          {/* 子视图 2：官方收款白名单库 */}
          {subTab === 'whitelist' && (
            <div className="space-y-4">
              <div className="ui-card p-4 bg-[#EFF6FF]/50 dark:bg-[#1E3A8A]/15 border-[#BFDBFE] dark:border-[#1E40AF] flex items-center justify-between flex-wrap gap-3">
                <div className="text-xs text-[#1E3A8A] dark:text-[#93C5FD] leading-relaxed">
                  <strong>白名单放行机制：</strong>凡列入下方白名单的对公银行尾号、官方 PayPal 邮箱、独立站域名与加密钱包均可正常发送；任何未登记的个人收款账号将在工作台被当场阻断，或在手机端发出 1 秒内触发高危报警。
                </div>
                <button
                  type="button"
                  onClick={() => setAddModalOpen(true)}
                  className="ui-btn-primary h-8 px-3.5 text-xs shrink-0"
                >
                  <Plus className="w-3.5 h-3.5" />
                  <span>添加白名单账户</span>
                </button>
              </div>

              {whitelists.length > 0 ? (
                <div className="grid grid-cols-1 md:grid-cols-2 gap-3.5">
                  {whitelists.map((wl) => (
                    <div
                      key={wl.id}
                      className={`ui-card p-4 flex items-center justify-between gap-4 transition-opacity ${
                        wl.enabled ? '' : 'opacity-55'
                      }`}
                    >
                      <div className="min-w-0 space-y-1">
                        <div className="flex items-center gap-2 flex-wrap">
                          <span className="text-[14px] font-semibold text-[#0F172A] dark:text-white">
                            {wl.label}
                          </span>
                          <Badge variant="neutral">{categoryLabels[wl.category]}</Badge>
                        </div>
                        <div className="font-mono text-xs text-[#2563EB] dark:text-[#60A5FA] truncate">
                          {wl.pattern}
                        </div>
                      </div>

                      <div className="flex items-center gap-3 shrink-0">
                        <Switch
                          checked={wl.enabled}
                          onChange={(next) => handleToggleWhitelist(wl, next)}
                          label="启用或暂停白名单"
                        />
                        <button
                          type="button"
                          onClick={() => handleDeleteWhitelist(wl.id)}
                          className="p-1.5 rounded-lg text-[#94A3B8] hover:text-rose-600 hover:bg-rose-50 dark:hover:bg-rose-950/40 transition-colors"
                          title="删除该账户"
                        >
                          <Trash2 className="w-4 h-4" />
                        </button>
                      </div>
                    </div>
                  ))}
                </div>
              ) : (
                <div className="ui-card p-12 text-center space-y-3">
                  <p className="text-sm font-medium text-[#334155] dark:text-[#CBD5E1]">
                    暂未录入公司官方收款白名单
                  </p>
                  <button
                    type="button"
                    onClick={() => setAddModalOpen(true)}
                    className="ui-btn-primary h-9 px-4 text-xs"
                  >
                    <Plus className="w-3.5 h-3.5" />
                    <span>添加首个官方收款账户</span>
                  </button>
                </div>
              )}
            </div>
          )}

          {/* 子视图 3：外部实时告警推送 */}
          {subTab === 'notifiers' && (
            <div className="space-y-4">
              <div className="ui-card p-4 bg-[#EFF6FF]/50 dark:bg-[#1E3A8A]/15 border-[#BFDBFE] dark:border-[#1E40AF] flex items-center justify-between flex-wrap gap-3">
                <div className="text-xs text-[#1E3A8A] dark:text-[#93C5FD] leading-relaxed">
                  <strong>7×24 小时离屏风控告警：</strong>当业务员在手机端退出关联设备、私发未报备收款方式或工作台触发防飞单拦截时，系统将在数秒内异步并发推送至管理员的<strong>企业微信 / 飞书 / 钉钉 / 自定义 Webhook</strong>，无需一直守在网页后台。
                </div>
                <button
                  type="button"
                  onClick={openCreateNotifier}
                  className="ui-btn-primary h-8 px-3.5 text-xs shrink-0"
                >
                  <Plus className="w-3.5 h-3.5" />
                  <span>添加推送渠道</span>
                </button>
              </div>

              {notifiers.length > 0 ? (
                <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
                  {notifiers.map((item) => {
                    const meta = PROVIDER_META[item.provider] || PROVIDER_META.webhook;
                    const testing = testingNotifierId === item.id;
                    return (
                      <div
                        key={item.id}
                        className={`ui-card p-5 flex flex-col justify-between gap-4 transition-opacity ${
                          item.enabled ? '' : 'opacity-60'
                        }`}
                      >
                        <div className="space-y-3 min-w-0">
                          <div className="flex items-start justify-between gap-3">
                            <div className="space-y-1.5 min-w-0">
                              <div className="flex items-center gap-2 flex-wrap">
                                <span className="text-[14.5px] font-semibold text-[#0F172A] dark:text-white truncate">
                                  {item.name}
                                </span>
                                <Badge variant={meta.badgeVariant}>{meta.label}</Badge>
                                <Badge variant={item.min_severity === 'critical' ? 'rose' : 'neutral'}>
                                  {SEVERITY_LABELS[item.min_severity] || item.min_severity}
                                </Badge>
                              </div>

                              <div className="space-y-1 text-xs text-[#475569] dark:text-[#94A3B8]">
                                <div className="font-mono text-xs text-[#2563EB] dark:text-[#60A5FA] truncate">
                                  {item.webhook_url_preview || '已配置 Webhook 地址'}
                                </div>
                              </div>
                            </div>

                            <Switch
                              checked={item.enabled}
                              onChange={(next) => handleToggleNotifier(item, next)}
                              label={`启用或暂停「${item.name}」`}
                            />
                          </div>

                          {(item.has_secret || item.proxy_url) && (
                            <div className="flex items-center gap-2 flex-wrap">
                              {item.has_secret && (
                                <Badge variant="emerald">
                                  <KeyRound className="w-3 h-3" />
                                  <span>已启用加签校验 ({item.secret_preview || '****'})</span>
                                </Badge>
                              )}
                              {item.proxy_url && (
                                <Badge variant="neutral">
                                  <Globe className="w-3 h-3" />
                                  <span className="font-mono truncate max-w-[220px]">
                                    代理 {item.proxy_url}
                                  </span>
                                </Badge>
                              )}
                            </div>
                          )}

                          {item.last_status === 'ok' && item.last_sent_at ? (
                            <div className="px-3 py-2 rounded-lg bg-emerald-50/75 dark:bg-emerald-950/30 border border-emerald-200/80 dark:border-emerald-900/50 text-xs text-emerald-700 dark:text-emerald-300 flex items-center gap-2">
                              <CheckCircle2 className="w-3.5 h-3.5 shrink-0" />
                              <span className="truncate">
                                最近推送成功 · {new Date(item.last_sent_at).toLocaleString('zh-CN')}
                              </span>
                            </div>
                          ) : item.last_status === 'error' ? (
                            <div className="px-3 py-2 rounded-lg bg-rose-50/85 dark:bg-rose-950/35 border border-rose-200 dark:border-rose-900/60 text-xs text-rose-700 dark:text-rose-300 flex items-start gap-2">
                              <AlertCircle className="w-3.5 h-3.5 shrink-0 mt-0.5" />
                              <div className="min-w-0 space-y-0.5">
                                <div className="font-medium">
                                  推送失败
                                  {item.last_sent_at
                                    ? ` · ${new Date(item.last_sent_at).toLocaleString('zh-CN')}`
                                    : ''}
                                </div>
                                <div className="break-all text-[11.5px] opacity-90">
                                  {item.last_error || '请检查目标地址与签名配置'}
                                </div>
                              </div>
                            </div>
                          ) : (
                            <div className="px-3 py-2 rounded-lg bg-[#F8FAFC] dark:bg-[#0D121D] border border-[#E2E8F0] dark:border-[#222B3C] text-xs text-[#64748B] dark:text-[#94A3B8]">
                              尚未触发过真实推送，建议点击下方「发送测试」校验连通性
                            </div>
                          )}
                        </div>

                        <div className="pt-3 border-t border-[#F1F5F9] dark:border-[#1E293B] flex items-center justify-between gap-2">
                          <button
                            type="button"
                            disabled={testing}
                            onClick={() => handleTestNotifier(item)}
                            className="ui-btn-secondary h-8 px-3 text-xs hover:border-[#2563EB] hover:text-[#2563EB]"
                          >
                            {testing ? (
                              <Loader2 className="w-3.5 h-3.5 animate-spin" />
                            ) : (
                              <Send className="w-3.5 h-3.5" />
                            )}
                            <span>{testing ? '测试推送中...' : '发送测试'}</span>
                          </button>

                          <div className="flex items-center gap-1.5">
                            <button
                              type="button"
                              onClick={() => openEditNotifier(item)}
                              className="ui-btn-secondary h-8 px-2.5 text-xs"
                              title="编辑通道配置"
                            >
                              <Pencil className="w-3.5 h-3.5" />
                              <span>编辑</span>
                            </button>
                            <button
                              type="button"
                              onClick={() => handleDeleteNotifier(item)}
                              className="p-1.5 rounded-lg text-[#94A3B8] hover:text-rose-600 hover:bg-rose-50 dark:hover:bg-rose-950/40 transition-colors"
                              title="删除该推送通道"
                            >
                              <Trash2 className="w-4 h-4" />
                            </button>
                          </div>
                        </div>
                      </div>
                    );
                  })}
                </div>
              ) : (
                <div className="ui-card p-14 text-center space-y-3">
                  <div className="w-11 h-11 rounded-2xl bg-[#EFF6FF] dark:bg-[#1E3A8A]/40 text-[#2563EB] dark:text-[#60A5FA] flex items-center justify-center mx-auto">
                    <BellRing className="w-5 h-5" />
                  </div>
                  <div className="space-y-1">
                    <p className="text-sm font-semibold text-[#0F172A] dark:text-white">
                      尚未接入外部实时告警机器人
                    </p>
                    <p className="text-xs text-[#64748B] dark:text-[#94A3B8] max-w-md mx-auto">
                      支持一键接入企业微信、飞书、钉钉群机器人与自定义 Webhook，确保老板随时在手机端秒收飞单与脱管警报。
                    </p>
                  </div>
                  <button
                    type="button"
                    onClick={openCreateNotifier}
                    className="ui-btn-primary h-9 px-4 text-xs"
                  >
                    <Plus className="w-3.5 h-3.5" />
                    <span>添加首个实时告警推送</span>
                  </button>
                </div>
              )}
            </div>
          )}
        </div>
      </div>

      {/* 攻防演练沙盘抽屉弹窗（按需呼出，不干扰日常生产界面） */}
      <Modal
        open={sandboxModalOpen && enableSandboxSim}
        onClose={() => setSandboxModalOpen(false)}
        title="防飞单攻防演练沙盘"
        subtitle="无需操作真实手机，一键触发模拟买家进线、LID 合流与违规飞单告警，验收防护链路"
        maxWidth="max-w-4xl"
      >
        <div className="space-y-4 max-h-[70vh] overflow-y-auto pr-1">
          {lastSimBanner && (
            <div className="p-3.5 rounded-xl border border-emerald-200 dark:border-emerald-900/60 bg-emerald-50/70 dark:bg-emerald-950/30 flex items-center justify-between gap-4">
              <div className="flex items-center gap-2 text-xs font-medium text-emerald-800 dark:text-emerald-300">
                <CheckCircle2 className="w-4 h-4 shrink-0 text-emerald-600" />
                <span>{lastSimBanner}</span>
              </div>
              <button
                type="button"
                onClick={() => {
                  setSandboxModalOpen(false);
                  setActiveTab('inbox');
                }}
                className="ui-btn-primary h-7.5 px-3 text-xs shrink-0"
              >
                去收件箱查看
              </button>
            </div>
          )}

          <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-3.5">
            {scenarios.map((sc) => {
              const busy = runningAction === sc.action;
              return (
                <div
                  key={sc.action}
                  className="ui-card p-4 flex flex-col justify-between gap-4"
                >
                  <div className="space-y-2.5">
                    <div className="flex items-center justify-between">
                      <div
                        className={`w-8 h-8 rounded-lg ${sc.tint} flex items-center justify-center`}
                      >
                        {sc.icon}
                      </div>
                      <span className="font-mono text-[11px] font-semibold text-[#94A3B8]">
                        STEP {sc.seq}
                      </span>
                    </div>
                    <div className="space-y-1">
                      <h4 className="text-[13.5px] font-semibold text-[#0F172A] dark:text-white">
                        {sc.title}
                      </h4>
                      <p className="text-xs text-[#64748B] dark:text-[#94A3B8] leading-relaxed">
                        {sc.desc}
                      </p>
                    </div>
                  </div>

                  <div className="pt-2.5 border-t border-[#F1F5F9] dark:border-[#1E293B] flex items-center justify-between">
                    <span className="text-[11px] text-[#94A3B8]">零封号风险</span>
                    <button
                      type="button"
                      disabled={runningAction !== ''}
                      onClick={() => runSim(sc.action)}
                      className="ui-btn-secondary h-7.5 px-2.5 text-xs hover:border-[#2563EB] hover:text-[#2563EB]"
                    >
                      <Play className="w-3 h-3" />
                      <span>{busy ? '注入中...' : '触发演练'}</span>
                    </button>
                  </div>
                </div>
              );
            })}
          </div>
        </div>
      </Modal>

      {/* 新增官方收款白名单弹窗 */}
      <Modal
        open={addModalOpen}
        onClose={() => setAddModalOpen(false)}
        title="添加公司官方收款白名单"
        subtitle="登记经过财务核准的官方收款账号、结账域名或钱包特征"
      >
        <form onSubmit={handleAddWhitelist} className="space-y-4">
          <div className="space-y-1.5">
            <label className="block text-[13px] font-medium text-[#334155] dark:text-[#CBD5E1]">
              账户类别
            </label>
            <SelectField
              value={wlCategory}
              onChange={(e) => setWlCategory(e.target.value as any)}
            >
              <option value="paypal_email">官方 PayPal / 企业邮箱</option>
              <option value="bank_account">对公银行卡号 / 后4位尾号</option>
              <option value="domain">官方独立站 / 结账域名</option>
              <option value="crypto_addr">官方 USDT / 加密钱包地址</option>
            </SelectField>
          </div>

          <div className="space-y-1.5">
            <label className="block text-[13px] font-medium text-[#334155] dark:text-[#CBD5E1]">
              匹配特征值
            </label>
            <input
              type="text"
              required
              autoFocus
              value={wlPattern}
              onChange={(e) => setWlPattern(e.target.value)}
              placeholder="例如：finance@company.com 或对公尾号 8899"
              className="w-full ui-input font-mono"
            />
          </div>

          <div className="space-y-1.5">
            <label className="block text-[13px] font-medium text-[#334155] dark:text-[#CBD5E1]">
              账户备注名称
            </label>
            <input
              type="text"
              required
              value={wlLabel}
              onChange={(e) => setWlLabel(e.target.value)}
              placeholder="例如：香港汇丰银行美金对公户"
              className="w-full ui-input"
            />
          </div>

          <div className="pt-2 flex items-center justify-end gap-2.5">
            <button
              type="button"
              onClick={() => setAddModalOpen(false)}
              className="ui-btn-secondary"
            >
              取消
            </button>
            <button type="submit" className="ui-btn-primary">
              确认添加白名单
            </button>
          </div>
        </form>
      </Modal>

      {/* 新增 / 编辑外部实时告警推送弹窗 */}
      <Modal
        open={notifierModalOpen}
        onClose={() => setNotifierModalOpen(false)}
        title={editingNotifier ? '编辑外部实时告警推送' : '配置外部实时告警推送'}
        subtitle={PROVIDER_META[nProvider]?.urlHint}
        maxWidth="max-w-xl"
      >
        <form onSubmit={handleSaveNotifier} className="space-y-4">
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3.5">
            <div className="space-y-1.5">
              <label className="block text-[13px] font-medium text-[#334155] dark:text-[#CBD5E1]">
                渠道名称
              </label>
              <input
                type="text"
                required
                autoFocus
                value={nName}
                onChange={(e) => setNName(e.target.value)}
                placeholder="例如：老板风控群通知"
                className="w-full ui-input"
              />
            </div>

            <div className="space-y-1.5">
              <label className="block text-[13px] font-medium text-[#334155] dark:text-[#CBD5E1]">
                推送平台
              </label>
              <SelectField
                value={nProvider}
                onChange={(e) => setNProvider(e.target.value as AlertNotifierProvider)}
              >
                <option value="wecom">企业微信群机器人</option>
                <option value="feishu">飞书群机器人</option>
                <option value="dingtalk">钉钉群机器人</option>
                <option value="webhook">自定义 JSON Webhook</option>
              </SelectField>
            </div>
          </div>

          <div className="space-y-1.5">
            <label className="block text-[13px] font-medium text-[#334155] dark:text-[#CBD5E1]">
              最低触发风险级别
            </label>
            <SelectField
              value={nMinSeverity}
              onChange={(e) => setNMinSeverity(e.target.value as AlertMinSeverity)}
            >
              <option value="critical">仅最高危警报（私发收款拦截 / 设备被踢下线）</option>
              <option value="high">高危及以上（含代理熔断与员工撤回固证，推荐）</option>
              <option value="all">全部风控事件（含客户侧消息撤回预警）</option>
            </SelectField>
          </div>

          <div className="space-y-1.5">
            <label className="block text-[13px] font-medium text-[#334155] dark:text-[#CBD5E1]">
              Webhook 推送地址
            </label>
            <input
              type="url"
              required={!editingNotifier || !editingNotifier.has_webhook_url}
              value={nWebhookURL}
              onChange={(e) => setNWebhookURL(e.target.value)}
              placeholder={
                editingNotifier?.has_webhook_url
                  ? `已配置：${editingNotifier.webhook_url_preview}（留空保持不变）`
                  : PROVIDER_META[nProvider]?.urlPlaceholder
              }
              className="w-full ui-input font-mono text-xs"
            />
          </div>

          {(nProvider === 'feishu' || nProvider === 'dingtalk' || nProvider === 'webhook') && (
            <div className="space-y-1.5">
              <div className="flex items-center justify-between gap-2">
                <label className="block text-[13px] font-medium text-[#334155] dark:text-[#CBD5E1]">
                  {nProvider === 'feishu'
                    ? '飞书签名校验 Secret（可选）'
                    : nProvider === 'dingtalk'
                    ? '钉钉加签密钥 SEC...（可选）'
                    : 'HMAC-SHA256 签名密钥（可选）'}
                </label>
                {editingNotifier?.has_secret && (
                  <button
                    type="button"
                    onClick={() => setNClearSecret((v) => !v)}
                    className={`text-[11px] px-2 py-0.5 rounded border transition-colors ${
                      nClearSecret
                        ? 'border-rose-300 bg-rose-50 text-rose-600 dark:border-rose-800 dark:bg-rose-950/40 dark:text-rose-300'
                        : 'border-[#CBD5E1] text-[#64748B] hover:text-rose-600 dark:border-[#334155]'
                    }`}
                  >
                    {nClearSecret ? '保存时将清除原密钥' : '清除已有密钥'}
                  </button>
                )}
              </div>
              <input
                type="password"
                disabled={nClearSecret}
                value={nSecret}
                onChange={(e) => setNSecret(e.target.value)}
                placeholder={
                  editingNotifier?.has_secret
                    ? `已启用：${editingNotifier.secret_preview}（留空保持不变）`
                    : '未开启机器人加签校验可留空'
                }
                className="w-full ui-input font-mono text-xs"
              />
            </div>
          )}

          <div className="space-y-1.5">
            <label className="block text-[13px] font-medium text-[#334155] dark:text-[#CBD5E1]">
              出口代理 Proxy URL（可选，支持 socks5:// 或 http(s)://）
            </label>
            <input
              type="text"
              value={nProxyURL}
              onChange={(e) => setNProxyURL(e.target.value)}
              placeholder="例如：socks5://127.0.0.1:1080（留空则服务器直连推送）"
              className="w-full ui-input font-mono text-xs"
            />
          </div>

          <div className="flex items-center justify-between pt-1">
            <span className="text-xs font-medium text-[#334155] dark:text-[#CBD5E1]">
              启用实时告警自动推送
            </span>
            <Switch checked={nEnabled} onChange={setNEnabled} label="启用此告警推送通道" />
          </div>

          <div className="pt-2 flex items-center justify-end gap-2.5">
            <button
              type="button"
              onClick={() => setNotifierModalOpen(false)}
              className="ui-btn-secondary"
            >
              取消
            </button>
            <button type="submit" disabled={savingNotifier} className="ui-btn-primary">
              {savingNotifier && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
              <span>{editingNotifier ? '保存修改' : '确认添加推送'}</span>
            </button>
          </div>
        </form>
      </Modal>
    </div>
  );
};
