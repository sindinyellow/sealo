import React, { useEffect, useState } from 'react';
import {
  Users,
  Trophy,
  MessageSquare,
  ShieldAlert,
  ShieldCheck,
  RefreshCw,
  ArrowRight,
  Globe2,
  Smartphone,
  TrendingUp,
  CheckCircle2,
} from 'lucide-react';
import { apiFetch, DashboardOverview } from '../lib/api';
import { formatCountryNameZh } from '../lib/country';
import { getColorMeta } from '../lib/dictionary';
import { useAppStore } from '../stores/appStore';
import { Avatar, Badge, StatCard } from './ui/Primitives';
import { toast } from './ui/Toast';

export const BossDashboardPanel: React.FC = () => {
  const { eventTick, setActiveTab, openDictModal } = useAppStore();
  const [data, setData] = useState<DashboardOverview | null>(null);
  const [loading, setLoading] = useState(true);

  const loadDashboard = async (manual = false) => {
    if (manual) setLoading(true);
    try {
      const res = await apiFetch<DashboardOverview>('/api/v1/dashboard/overview');
      setData(res);
      if (manual) toast.info('经营与风控数据已刷新');
    } catch (err: any) {
      if (manual) toast.error(err.message || '加载看板失败');
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    loadDashboard(false);
  }, [eventTick]);

  const kpis = data?.kpis;
  const totalContacts = kpis?.total_contacts ?? 0;
  const wonContacts = kpis?.won_contacts ?? 0;
  const winRate = totalContacts > 0 ? Math.round((wonContacts / totalContacts) * 100) : 0;

  const trend = data?.trend_7d || [];
  const maxMsgPeak = Math.max(
    4,
    ...trend.map((d) => Math.max(d.inbound_msgs, d.outbound_msgs, d.new_contacts))
  );

  const totalCountryCount = Math.max(
    1,
    (data?.top_countries || []).reduce((acc, item) => acc + item.count, 0)
  );

  return (
    <div className="flex-1 flex flex-col h-full overflow-hidden bg-[#F8FAFC] dark:bg-[#0D121D]">
      {/* 顶栏 */}
      <div className="h-[60px] px-7 border-b border-[#E2E8F0] dark:border-[#222B3C] bg-white dark:bg-[#121826] flex items-center justify-between gap-4 shrink-0">
        <div className="flex items-center gap-3 min-w-0">
          <h1 className="text-[16px] font-semibold text-[#0F172A] dark:text-white truncate">
            经营与风控全景看板
          </h1>
          <Badge variant="blue" className="hidden sm:inline-flex">
            管理层全局视角
          </Badge>
        </div>

        <div className="flex items-center gap-2.5 shrink-0">
          <button
            type="button"
            onClick={() => loadDashboard(true)}
            className="ui-btn-secondary h-8.5 px-3 text-xs"
          >
            <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />
            <span>刷新数据</span>
          </button>
          <button
            type="button"
            onClick={() => setActiveTab('inbox')}
            className="ui-btn-primary h-8.5 px-3.5 text-xs"
          >
            <span>进入统一收件箱</span>
            <ArrowRight className="w-3.5 h-3.5" />
          </button>
        </div>
      </div>

      {/* 主体 */}
      <div className="flex-1 overflow-y-auto px-7 py-6">
        <div className="max-w-6xl mx-auto space-y-6">
          {/* 1. 核心经营与风控 4 卡 */}
          <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-4">
            <StatCard
              label="沉淀客户总资产"
              value={totalContacts}
              hint={`今日新进线 +${kpis?.today_new_contacts ?? 0} · 待回未读 ${kpis?.unread_messages ?? 0}`}
              tone="blue"
              icon={<Users className="w-4 h-4" />}
            />
            <StatCard
              label="已成交锁单客户"
              value={wonContacts}
              hint={`整体成交率 ${winRate}% · 跟进洽谈 ${kpis?.following_contacts ?? 0}`}
              tone="emerald"
              icon={<Trophy className="w-4 h-4" />}
            />
            <StatCard
              label="今日双向沟通量"
              value={(kpis?.today_inbound_msgs ?? 0) + (kpis?.today_outbound_msgs ?? 0)}
              hint={`买家进线 ${kpis?.today_inbound_msgs ?? 0} 条 · 团队发出 ${kpis?.today_outbound_msgs ?? 0} 条`}
              tone="blue"
              icon={<MessageSquare className="w-4 h-4" />}
            />
            <StatCard
              label="风控拦截与黑匣固证"
              value={(kpis?.shield_blocked_total ?? 0) + (kpis?.revoked_captured_total ?? 0)}
              hint={
                (kpis?.open_alerts ?? 0) > 0
                  ? `存在 ${kpis?.open_alerts} 条高危告警待核查`
                  : `阻断 ${kpis?.shield_blocked_total ?? 0} 次 · 防撤回 ${kpis?.revoked_captured_total ?? 0} 条`
              }
              tone={(kpis?.open_alerts ?? 0) > 0 ? 'rose' : 'emerald'}
              icon={
                (kpis?.open_alerts ?? 0) > 0 ? (
                  <ShieldAlert className="w-4 h-4" />
                ) : (
                  <ShieldCheck className="w-4 h-4" />
                )
              }
            />
          </div>

          {/* 2. 近 7 日进线沟通趋势 + 客户漏斗与国家分布 */}
          <div className="grid grid-cols-1 lg:grid-cols-3 gap-5">
            {/* 近 7 日趋势图 */}
            <div className="lg:col-span-2 ui-card p-5 flex flex-col justify-between space-y-5">
              <div className="flex items-center justify-between flex-wrap gap-3">
                <div>
                  <h2 className="text-[14.5px] font-semibold text-[#0F172A] dark:text-white flex items-center gap-2">
                    <TrendingUp className="w-4 h-4 text-[#2563EB]" />
                    <span>近 7 日海外询盘与消息活跃趋势</span>
                  </h2>
                  <p className="text-xs text-[#64748B] dark:text-[#94A3B8] mt-0.5">
                    对比每日买家进线量、坐席跟进回复量及新增建档客户数
                  </p>
                </div>

                <div className="flex items-center gap-4 text-xs text-[#64748B] dark:text-[#94A3B8]">
                  <span className="inline-flex items-center gap-1.5">
                    <span className="w-2.5 h-2.5 rounded-sm bg-[#2563EB]" />
                    买家进线
                  </span>
                  <span className="inline-flex items-center gap-1.5">
                    <span className="w-2.5 h-2.5 rounded-sm bg-emerald-500" />
                    坐席回复
                  </span>
                  <span className="inline-flex items-center gap-1.5">
                    <span className="w-2 h-2 rounded-full bg-indigo-500" />
                    新客建档
                  </span>
                </div>
              </div>

              <div className="h-[190px] pt-4 pb-1 px-2 border-t border-[#F1F5F9] dark:border-[#1E293B] grid grid-cols-7 gap-3 items-end">
                {trend.map((day) => {
                  const inHeight = Math.max(
                    day.inbound_msgs > 0 ? 12 : 4,
                    Math.round((day.inbound_msgs / maxMsgPeak) * 128)
                  );
                  const outHeight = Math.max(
                    day.outbound_msgs > 0 ? 12 : 4,
                    Math.round((day.outbound_msgs / maxMsgPeak) * 128)
                  );
                  return (
                    <div
                      key={day.date}
                      className="flex flex-col items-center justify-end h-full group"
                    >
                      <div className="mb-1.5 min-h-[18px] flex items-center justify-center">
                        {day.new_contacts > 0 && (
                          <span className="px-1.5 py-0.5 rounded-full bg-indigo-50 dark:bg-indigo-950/60 text-indigo-600 dark:text-indigo-300 font-mono text-[10px] font-semibold">
                            +{day.new_contacts}客
                          </span>
                        )}
                      </div>

                      <div className="w-full flex items-end justify-center gap-1.5 h-[132px] px-1 rounded-lg group-hover:bg-[#F8FAFC] dark:group-hover:bg-[#172033] transition-colors">
                        <div
                          title={`${day.date} 买家进线：${day.inbound_msgs} 条`}
                          style={{ height: `${inHeight}px` }}
                          className={`w-3.5 rounded-t-md transition-all duration-300 ${
                            day.inbound_msgs > 0
                              ? 'bg-[#2563EB] dark:bg-[#3B82F6]'
                              : 'bg-[#E2E8F0] dark:bg-[#1E293B]'
                          }`}
                        />
                        <div
                          title={`${day.date} 坐席发出：${day.outbound_msgs} 条`}
                          style={{ height: `${outHeight}px` }}
                          className={`w-3.5 rounded-t-md transition-all duration-300 ${
                            day.outbound_msgs > 0
                              ? 'bg-emerald-500 dark:bg-emerald-400'
                              : 'bg-[#E2E8F0] dark:bg-[#1E293B]'
                          }`}
                        />
                      </div>

                      <div className="mt-2 font-mono text-[11px] text-[#64748B] dark:text-[#94A3B8]">
                        {day.date}
                      </div>
                    </div>
                  );
                })}
              </div>
            </div>

            {/* 阶段漏斗与国家地区分布 */}
            <div className="ui-card p-5 flex flex-col justify-between space-y-5">
              <div className="space-y-3">
                <div className="flex items-center justify-between gap-2">
                  <h2 className="text-[14.5px] font-semibold text-[#0F172A] dark:text-white flex items-center gap-2">
                    <Globe2 className="w-4 h-4 text-[#2563EB]" />
                    <span>跟进漏斗与重点客源国</span>
                  </h2>
                  <button
                    type="button"
                    onClick={() => openDictModal('stages')}
                    className="text-xs font-medium text-[#2563EB] dark:text-[#60A5FA] hover:underline"
                  >
                    自定义漏斗
                  </button>
                </div>

                <div className="space-y-2.5 pt-1">
                  {(data?.stage_breakdown || []).map((st) => {
                    const pct =
                      totalContacts > 0 ? Math.round((st.count / totalContacts) * 100) : 0;
                    const barColor = st.color
                      ? getColorMeta(st.color).barClass
                      : st.stage === 'won'
                      ? 'bg-emerald-500'
                      : st.stage === 'lost'
                      ? 'bg-slate-400'
                      : 'bg-[#2563EB]';
                    return (
                      <div key={st.stage} className="space-y-1">
                        <div className="flex items-center justify-between text-xs">
                          <span className="font-medium text-[#334155] dark:text-[#CBD5E1] inline-flex items-center gap-1.5">
                            <span
                              className={`w-2 h-2 rounded-full ${
                                st.color ? getColorMeta(st.color).dotClass : barColor
                              }`}
                            />
                            <span>{st.label}</span>
                          </span>
                          <span className="font-mono text-[#64748B]">
                            {st.count} 人 ({pct}%)
                          </span>
                        </div>
                        <div className="h-1.5 w-full rounded-full bg-[#EEF2F6] dark:bg-[#1E293B] overflow-hidden">
                          <div
                            className={`h-full rounded-full ${barColor} transition-all duration-300`}
                            style={{ width: `${Math.max(pct, st.count > 0 ? 6 : 0)}%` }}
                          />
                        </div>
                      </div>
                    );
                  })}
                </div>
              </div>

              <div className="pt-4 border-t border-[#F1F5F9] dark:border-[#1E293B] space-y-2.5">
                <div className="text-xs font-semibold text-[#64748B] dark:text-[#94A3B8]">
                  TOP 海外买家国家 / 地区
                </div>
                {(data?.top_countries || []).length > 0 ? (
                  <div className="flex flex-wrap gap-1.5">
                    {data?.top_countries.map((c) => {
                      const share = Math.round((c.count / totalCountryCount) * 100);
                      const zhCountry = formatCountryNameZh(c.country_code) || '未知地区';
                      return (
                        <span
                          key={c.country_code}
                          className="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-lg bg-[#F8FAFC] dark:bg-[#172033] border border-[#E2E8F0] dark:border-[#26334D] text-xs"
                        >
                          <span className="font-semibold text-[#0F172A] dark:text-white">
                            {zhCountry}
                          </span>
                          <span className="font-mono text-[11px] text-[#64748B]">
                            {c.count} ({share}%)
                          </span>
                        </span>
                      );
                    })}
                  </div>
                ) : (
                  <div className="text-xs text-[#94A3B8]">暂无进线国家统计</div>
                )}
              </div>
            </div>
          </div>

          {/* 3. 坐席业绩与合规龙虎榜 + 通道健康与最新风控警报 */}
          <div className="grid grid-cols-1 lg:grid-cols-5 gap-5">
            {/* 坐席排行榜 */}
            <div className="lg:col-span-3 ui-card overflow-hidden flex flex-col">
              <div className="px-5 py-4 border-b border-[#E2E8F0] dark:border-[#222B3C] flex items-center justify-between">
                <div>
                  <h2 className="text-[14.5px] font-semibold text-[#0F172A] dark:text-white">
                    团队坐席转化与风控合规榜
                  </h2>
                  <p className="text-xs text-[#64748B] dark:text-[#94A3B8] mt-0.5">
                    量化每位业务员的客户承接量、锁单转化与敏感收款行为审计
                  </p>
                </div>
                <button
                  type="button"
                  onClick={() => setActiveTab('seats')}
                  className="text-xs font-medium text-[#2563EB] dark:text-[#60A5FA] hover:underline"
                >
                  管理坐席
                </button>
              </div>

              <div className="overflow-x-auto">
                <table className="w-full text-left border-collapse">
                  <thead>
                    <tr className="border-b border-[#F1F5F9] dark:border-[#1E293B] text-[11.5px] font-semibold text-[#64748B] bg-[#F8FAFC]/60 dark:bg-[#0F1522]">
                      <th className="py-2.5 px-4">业务成员</th>
                      <th className="py-2.5 px-3 text-right">负责客户</th>
                      <th className="py-2.5 px-3 text-right">已成交</th>
                      <th className="py-2.5 px-3 text-right">7日跟进</th>
                      <th className="py-2.5 px-3 text-right">待回未读</th>
                      <th className="py-2.5 px-4 text-right">合规审计</th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-[#F1F5F9] dark:divide-[#1E293B] text-[13px]">
                    {(data?.seat_leaderboard || []).map((seat) => (
                      <tr
                        key={seat.user_id}
                        className="hover:bg-[#F8FAFC]/80 dark:hover:bg-[#161F31] transition-colors"
                      >
                        <td className="py-3 px-4">
                          <div className="flex items-center gap-2.5">
                            <Avatar name={seat.display_name} src={seat.avatar_url} size="sm" />
                            <div className="min-w-0">
                              <div className="font-semibold text-[#0F172A] dark:text-white truncate">
                                {seat.display_name}
                              </div>
                              <div className="text-[11px] text-[#94A3B8] font-mono">
                                @{seat.username} · {seat.role === 'admin' ? '超管' : '业务'}
                              </div>
                            </div>
                          </div>
                        </td>
                        <td className="py-3 px-3 text-right font-mono font-medium">
                          {seat.owned_contacts}
                        </td>
                        <td className="py-3 px-3 text-right font-mono font-semibold text-emerald-600 dark:text-emerald-400">
                          {seat.won_contacts}
                        </td>
                        <td className="py-3 px-3 text-right font-mono text-[#475569] dark:text-[#CBD5E1]">
                          {seat.outbound_msgs_7d}
                        </td>
                        <td className="py-3 px-3 text-right font-mono">
                          {seat.unread_pending > 0 ? (
                            <Badge variant="amber">{seat.unread_pending}</Badge>
                          ) : (
                            <span className="text-[#94A3B8]">0</span>
                          )}
                        </td>
                        <td className="py-3 px-4 text-right">
                          {seat.risk_count > 0 ? (
                            <button
                              type="button"
                              onClick={() => setActiveTab('alerts')}
                              className="inline-flex"
                            >
                              <Badge variant="rose" dot>
                                {seat.risk_count} 次预警
                              </Badge>
                            </button>
                          ) : (
                            <Badge variant="emerald">零违规</Badge>
                          )}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </div>

            {/* 通道状态矩阵 + 最新风控动态 */}
            <div className="lg:col-span-2 space-y-5">
              {/* 通道在线健康度 */}
              <div className="ui-card p-5 space-y-3.5">
                <div className="flex items-center justify-between">
                  <h3 className="text-[14px] font-semibold text-[#0F172A] dark:text-white flex items-center gap-2">
                    <Smartphone className="w-4 h-4 text-[#2563EB]" />
                    <span>WhatsApp 通道在线态势</span>
                  </h3>
                  <button
                    type="button"
                    onClick={() => setActiveTab('channels')}
                    className="text-xs font-medium text-[#2563EB] dark:text-[#60A5FA] hover:underline"
                  >
                    通道管理
                  </button>
                </div>

                <div className="flex items-center gap-2 text-xs">
                  <Badge variant="emerald" dot>
                    在线 {kpis?.online_channels ?? 0} / {kpis?.total_channels ?? 0}
                  </Badge>
                  {(kpis?.tripped_channels ?? 0) > 0 && (
                    <Badge variant="rose" dot>
                      代理熔断 {kpis?.tripped_channels}
                    </Badge>
                  )}
                </div>

                <div className="space-y-2 max-h-[148px] overflow-y-auto pr-1">
                  {(data?.channels || []).map((ch) => (
                    <div
                      key={ch.id}
                      className="px-3 py-2 rounded-lg bg-[#F8FAFC] dark:bg-[#0D121D] border border-[#E2E8F0] dark:border-[#222B3C] flex items-center justify-between gap-2 text-xs"
                    >
                      <div className="min-w-0">
                        <div className="font-medium text-[#0F172A] dark:text-white truncate">
                          {ch.name}
                        </div>
                        <div className="font-mono text-[11px] text-[#94A3B8] truncate">
                          {ch.phone || '待扫码配对'} ·{' '}
                          {ch.share_mode === 'shared_main' ? '公共主号' : '员工私号'}
                        </div>
                      </div>
                      <Badge
                        variant={
                          ch.circuit_state === 'tripped' || ch.status === 'kicked'
                            ? 'rose'
                            : ch.status === 'online'
                            ? 'emerald'
                            : 'neutral'
                        }
                      >
                        {ch.circuit_state === 'tripped'
                          ? '已熔断'
                          : ch.status === 'online'
                          ? '在线'
                          : ch.status === 'kicked'
                          ? '被踢出'
                          : '离线'}
                      </Badge>
                    </div>
                  ))}
                  {(data?.channels || []).length === 0 && (
                    <div className="text-xs text-[#94A3B8] py-3 text-center">
                      暂未绑定 WhatsApp 业务通道
                    </div>
                  )}
                </div>
              </div>

              {/* 最新风险快讯 */}
              <div className="ui-card p-5 space-y-3.5">
                <div className="flex items-center justify-between">
                  <h3 className="text-[14px] font-semibold text-[#0F172A] dark:text-white flex items-center gap-2">
                    <ShieldAlert className="w-4 h-4 text-rose-600" />
                    <span>最新敏感风控事件</span>
                  </h3>
                  <button
                    type="button"
                    onClick={() => setActiveTab('alerts')}
                    className="text-xs font-medium text-[#2563EB] dark:text-[#60A5FA] hover:underline"
                  >
                    全部日志
                  </button>
                </div>

                {(data?.recent_alerts || []).length > 0 ? (
                  <div className="space-y-2">
                    {data?.recent_alerts.slice(0, 4).map((al) => (
                      <div
                        key={al.id}
                        onClick={() => setActiveTab('alerts')}
                        className="p-2.5 rounded-lg bg-[#F8FAFC] dark:bg-[#0D121D] border border-[#E2E8F0] dark:border-[#222B3C] hover:border-[#94A3B8] cursor-pointer transition-colors space-y-1"
                      >
                        <div className="flex items-center justify-between gap-2">
                          <Badge variant={al.is_resolved ? 'neutral' : 'rose'} dot={!al.is_resolved}>
                            {al.is_resolved ? '已核查' : '待核查'}
                          </Badge>
                          <span className="font-mono text-[10.5px] text-[#94A3B8]">
                            {new Date(al.created_at).toLocaleTimeString('zh-CN', {
                              hour: '2-digit',
                              minute: '2-digit',
                            })}
                          </span>
                        </div>
                        <p className="text-xs text-[#334155] dark:text-[#CBD5E1] line-clamp-2 leading-relaxed">
                          {al.summary}
                        </p>
                      </div>
                    ))}
                  </div>
                ) : (
                  <div className="py-6 text-center space-y-1.5">
                    <CheckCircle2 className="w-5 h-5 text-emerald-500 mx-auto" />
                    <p className="text-xs text-[#64748B]">全团队运行平稳，暂无违规告警</p>
                  </div>
                )}
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>
  );
};
