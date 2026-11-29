import React, { useRef, useState } from 'react';
import {
  MessageSquare,
  LayoutDashboard,
  Smartphone,
  Users,
  Settings,
  ShieldAlert,
  BookMarked,
  Sun,
  Moon,
  LogOut,
  X,
  ArrowUpRight,
  PanelLeftClose,
  PanelLeftOpen,
  FolderKanban,
  Camera,
  Loader2,
  Pencil,
  UserCog,
  RotateCcw,
  Bot,
  Sparkles,
} from 'lucide-react';
import { apiFetch, apiUpload } from '../lib/api';
import { NavTab, useAppStore } from '../stores/appStore';
import { InboxThreeColumn } from '../components/InboxThreeColumn';
import { BossDashboardPanel } from '../components/BossDashboardPanel';
import { CustomerCrmPanel } from '../components/CustomerCrmPanel';
import { AICustomerServicePanel } from '../components/AICustomerServicePanel';
import { ChannelsPanel } from '../components/ChannelsPanel';
import { AlertsSimPanel } from '../components/AlertsSimPanel';
import { TeamSeatsPanel } from '../components/TeamSeatsPanel';
import { DictionarySettingsPanel } from '../components/DictionarySettingsPanel';
import { SystemSettingsPanel } from '../components/SystemSettingsPanel';
import { DictionaryManagerModal } from '../components/DictionaryManagerModal';
import { CopilotDrawer } from '../components/CopilotDrawer';
import { SealoMark } from '../components/SealoMark';
import { Avatar, Badge, Modal } from '../components/ui/Primitives';
import { toast } from '../components/ui/Toast';

export const WorkspaceLayout: React.FC = () => {
  const {
    companyName,
    user,
    stats,
    theme,
    toggleTheme,
    sidebarCollapsed,
    toggleSidebar,
    activeTab,
    setActiveTab,
    copilotOpen,
    toggleCopilot,
    wsConnected,
    liveBannerAlert,
    dismissBannerAlert,
    refreshMe,
    logout,
  } = useAppStore();

  const avatarInputRef = useRef<HTMLInputElement | null>(null);
  const [uploadingAvatar, setUploadingAvatar] = useState(false);

  const [profileModalOpen, setProfileModalOpen] = useState(false);
  const [selfDisplayName, setSelfDisplayName] = useState('');
  const [currentPassword, setCurrentPassword] = useState('');
  const [newPassword, setNewPassword] = useState('');
  const [confirmPassword, setConfirmPassword] = useState('');
  const [savingProfile, setSavingProfile] = useState(false);

  const openProfileModal = () => {
    setSelfDisplayName(user?.display_name || '');
    setCurrentPassword('');
    setNewPassword('');
    setConfirmPassword('');
    setProfileModalOpen(true);
  };

  const handleDeleteMyAvatar = async () => {
    try {
      await apiFetch('/api/v1/me/avatar', { method: 'DELETE' });
      await refreshMe();
      toast.info('已恢复默认头像');
    } catch (err: any) {
      toast.error(err.message || '恢复默认头像失败');
    }
  };

  const handleSaveMyProfile = async (e: React.FormEvent) => {
    e.preventDefault();
    const cleanName = selfDisplayName.trim();
    if (!cleanName) {
      toast.error('个人显示姓名不能为空');
      return;
    }
    const wantsPasswordChange = newPassword !== '' || confirmPassword !== '';
    if (wantsPasswordChange) {
      if (!currentPassword) {
        toast.error('修改密码时请输入当前原密码');
        return;
      }
      if (newPassword.length < 6) {
        toast.error('新密码长度至少 6 位');
        return;
      }
      if (newPassword !== confirmPassword) {
        toast.error('两次输入的新密码不一致');
        return;
      }
    }

    setSavingProfile(true);
    try {
      await apiFetch('/api/v1/me', {
        method: 'PATCH',
        body: JSON.stringify({
          display_name: cleanName,
          ...(wantsPasswordChange
            ? { current_password: currentPassword, new_password: newPassword }
            : {}),
        }),
      });
      await refreshMe();
      setProfileModalOpen(false);
      toast.success(wantsPasswordChange ? '个人资料与登录密码已更新' : '个人资料已更新');
    } catch (err: any) {
      toast.error(err.message || '更新个人资料失败');
    } finally {
      setSavingProfile(false);
    }
  };

  const handleMyAvatarChange = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    if (!file) return;
    if (file.size > 5 * 1024 * 1024) {
      toast.error('头像图片不能超过 5MB');
      e.target.value = '';
      return;
    }
    setUploadingAvatar(true);
    try {
      const fd = new FormData();
      fd.append('file', file);
      await apiUpload('/api/v1/me/avatar', fd);
      await refreshMe();
      toast.success('个人头像已更新');
    } catch (err: any) {
      toast.error(err.message || '上传头像失败');
    } finally {
      setUploadingAvatar(false);
      e.target.value = '';
    }
  };

  const coreNav: {
    id: NavTab;
    label: string;
    icon: React.ReactNode;
    count?: number;
  }[] = [
    {
      id: 'inbox',
      label: '统一收件箱',
      icon: <MessageSquare className="w-[17px] h-[17px] shrink-0" />,
    },
    {
      id: 'channels',
      label: '消息通道',
      icon: <Smartphone className="w-[17px] h-[17px] shrink-0" />,
      count: stats.total_channels > 0 ? stats.total_channels : undefined,
    },
  ];

  const adminNav: {
    id: NavTab;
    label: string;
    icon: React.ReactNode;
    alertCount?: number;
  }[] = [
    {
      id: 'dashboard',
      label: '经营看板',
      icon: <LayoutDashboard className="w-[17px] h-[17px] shrink-0" />,
    },
    {
      id: 'crm',
      label: '客户资产 CRM',
      icon: <FolderKanban className="w-[17px] h-[17px] shrink-0" />,
    },
    {
      id: 'ai_service',
      label: 'AI 智能客服',
      icon: <Sparkles className="w-[17px] h-[17px] shrink-0" />,
    },
    {
      id: 'alerts',
      label: '风控盾与白名单',
      icon: <ShieldAlert className="w-[17px] h-[17px] shrink-0" />,
      alertCount: stats.open_alerts,
    },
    {
      id: 'seats',
      label: '团队成员坐席',
      icon: <Users className="w-[17px] h-[17px] shrink-0" />,
    },
    {
      id: 'dictionaries',
      label: '业务字典配置',
      icon: <BookMarked className="w-[17px] h-[17px] shrink-0" />,
    },
    {
      id: 'settings',
      label: '安全与系统设置',
      icon: <Settings className="w-[17px] h-[17px] shrink-0" />,
    },
  ];

  return (
    <div className="h-screen w-screen flex bg-[#F3F5F9] dark:bg-[#0B0F19] text-[#0F172A] dark:text-[#F1F5F9] overflow-hidden">
      {/* 左侧支持折叠成窄图标轨 (Rail Mode) 的应用导航栏 */}
      <aside
        className={`${
          sidebarCollapsed ? 'w-[68px] px-2' : 'w-[238px] px-3'
        } shrink-0 flex flex-col justify-between py-3 select-none transition-[width,padding] duration-200 ease-out`}
      >
        <div className="space-y-4">
          {/* 顶部企业品牌卡片 + 折叠按钮 */}
          {sidebarCollapsed ? (
            <div className="flex flex-col items-center gap-2">
              <button
                type="button"
                onClick={toggleSidebar}
                title={`${companyName || 'Sealo'} · 点击展开侧边栏`}
                className="w-11 h-11 rounded-xl bg-white/90 dark:bg-[#121826] border border-[#E2E8F0]/90 dark:border-[#222B3C] shadow-[0_1px_2px_rgba(15,23,42,0.03)] flex items-center justify-center hover:border-[#2563EB] transition-colors"
              >
                <SealoMark className="w-7 h-7 shrink-0" />
              </button>
              <button
                type="button"
                onClick={toggleSidebar}
                title="展开导航栏"
                className="w-9 h-7 rounded-lg text-[#64748B] hover:text-[#0F172A] dark:hover:text-white hover:bg-white/70 dark:hover:bg-[#161F30] flex items-center justify-center transition-colors"
              >
                <PanelLeftOpen className="w-4 h-4" />
              </button>
            </div>
          ) : (
            <div className="px-3 py-2.5 rounded-xl bg-white/90 dark:bg-[#121826] border border-[#E2E8F0]/90 dark:border-[#222B3C] shadow-[0_1px_2px_rgba(15,23,42,0.03)] flex items-center gap-2.5">
              <SealoMark className="w-8 h-8 shrink-0" />
              <div className="min-w-0 flex-1">
                <div className="text-[13.5px] font-semibold text-[#0F172A] dark:text-white truncate leading-tight">
                  {companyName || 'Sealo Workspace'}
                </div>
                <div className="mt-1 flex items-center gap-1.5">
                  <Badge variant="emerald" className="!px-1.5 !py-0 !text-[10.5px]">
                    开源版
                  </Badge>
                </div>
              </div>
              <button
                type="button"
                onClick={toggleSidebar}
                title="收起为窄图标栏"
                className="p-1.5 rounded-lg text-[#94A3B8] hover:text-[#0F172A] dark:hover:text-white hover:bg-[#F1F5F9] dark:hover:bg-[#1E293B] transition-colors shrink-0"
              >
                <PanelLeftClose className="w-4 h-4" />
              </button>
            </div>
          )}

          {/* 导航分组 */}
          <nav className={sidebarCollapsed ? 'space-y-2 flex flex-col items-center' : 'space-y-4'}>
            <div className={sidebarCollapsed ? 'space-y-1.5 w-full flex flex-col items-center' : 'space-y-1'}>
              {!sidebarCollapsed && (
                <div className="px-2.5 text-[11.5px] font-medium text-[#94A3B8] dark:text-[#64748B]">
                  日常沟通
                </div>
              )}
              {coreNav.map((item) => {
                const active = activeTab === item.id;
                if (sidebarCollapsed) {
                  return (
                    <button
                      key={item.id}
                      type="button"
                      title={item.label}
                      onClick={() => setActiveTab(item.id)}
                      className={`relative w-10 h-10 rounded-xl flex items-center justify-center transition-all ${
                        active
                          ? 'bg-white dark:bg-[#192234] text-[#2563EB] dark:text-[#60A5FA] shadow-[0_1px_2px_rgba(15,23,42,0.08),0_0_0_1px_rgba(37,99,235,0.2)] dark:border dark:border-[#28354C]'
                          : 'text-[#475569] dark:text-[#94A3B8] hover:text-[#0F172A] dark:hover:text-white hover:bg-white/60 dark:hover:bg-[#141B29]'
                      }`}
                    >
                      {item.icon}
                    </button>
                  );
                }
                return (
                  <button
                    key={item.id}
                    type="button"
                    onClick={() => setActiveTab(item.id)}
                    className={`w-full h-9 px-3 rounded-lg text-[13.5px] flex items-center justify-between transition-all ${
                      active
                        ? 'bg-white dark:bg-[#192234] text-[#2563EB] dark:text-[#60A5FA] font-semibold shadow-[0_1px_2px_rgba(15,23,42,0.06),0_0_0_1px_rgba(15,23,42,0.05)] dark:shadow-none dark:border dark:border-[#28354C]'
                        : 'text-[#475569] dark:text-[#94A3B8] font-medium hover:text-[#0F172A] dark:hover:text-white hover:bg-white/60 dark:hover:bg-[#141B29]'
                    }`}
                  >
                    <span className="flex items-center gap-2.5 truncate">
                      {item.icon}
                      <span className="truncate">{item.label}</span>
                    </span>
                    {item.count !== undefined && (
                      <span
                        className={`font-mono text-[11px] px-1.5 py-0.2 rounded-md ${
                          active
                            ? 'bg-[#EFF6FF] text-[#2563EB] dark:bg-[#2563EB]/25 dark:text-[#93C5FD]'
                            : 'bg-[#E2E8F0]/70 dark:bg-[#1E293B] text-[#64748B]'
                        }`}
                      >
                        {item.count}
                      </span>
                    )}
                  </button>
                );
              })}
            </div>

            {user?.role === 'admin' && (
              <div
                className={
                  sidebarCollapsed
                    ? 'pt-2 border-t border-[#E2E8F0] dark:border-[#1E293B] space-y-1.5 w-full flex flex-col items-center'
                    : 'space-y-1'
                }
              >
                {!sidebarCollapsed && (
                  <div className="px-2.5 text-[11.5px] font-medium text-[#94A3B8] dark:text-[#64748B]">
                    经营与风控
                  </div>
                )}
                {adminNav.map((item) => {
                  const active = activeTab === item.id;
                  if (sidebarCollapsed) {
                    return (
                      <button
                        key={item.id}
                        type="button"
                        title={item.label}
                        onClick={() => setActiveTab(item.id)}
                        className={`relative w-10 h-10 rounded-xl flex items-center justify-center transition-all ${
                          active
                            ? 'bg-white dark:bg-[#192234] text-[#2563EB] dark:text-[#60A5FA] shadow-[0_1px_2px_rgba(15,23,42,0.08),0_0_0_1px_rgba(37,99,235,0.2)] dark:border dark:border-[#28354C]'
                            : 'text-[#475569] dark:text-[#94A3B8] hover:text-[#0F172A] dark:hover:text-white hover:bg-white/60 dark:hover:bg-[#141B29]'
                        }`}
                      >
                        {item.icon}
                        {item.alertCount !== undefined && item.alertCount > 0 && (
                          <span className="absolute -top-0.5 -right-0.5 min-w-[16px] h-[16px] px-1 rounded-full bg-rose-600 text-white font-mono text-[10px] font-semibold flex items-center justify-center shadow-sm">
                            {item.alertCount > 9 ? '9+' : item.alertCount}
                          </span>
                        )}
                      </button>
                    );
                  }
                  return (
                    <button
                      key={item.id}
                      type="button"
                      onClick={() => setActiveTab(item.id)}
                      className={`w-full h-9 px-3 rounded-lg text-[13.5px] flex items-center justify-between transition-all ${
                        active
                          ? 'bg-white dark:bg-[#192234] text-[#2563EB] dark:text-[#60A5FA] font-semibold shadow-[0_1px_2px_rgba(15,23,42,0.06),0_0_0_1px_rgba(15,23,42,0.05)] dark:shadow-none dark:border dark:border-[#28354C]'
                          : 'text-[#475569] dark:text-[#94A3B8] font-medium hover:text-[#0F172A] dark:hover:text-white hover:bg-white/60 dark:hover:bg-[#141B29]'
                      }`}
                    >
                      <span className="flex items-center gap-2.5 truncate">
                        {item.icon}
                        <span className="truncate">{item.label}</span>
                      </span>
                      {item.alertCount !== undefined && item.alertCount > 0 && (
                        <span className="whitespace-nowrap shrink-0 px-1.5 py-0.5 rounded-full bg-rose-600 text-white font-mono text-[11px] font-semibold leading-none shadow-sm shadow-rose-500/30">
                          {item.alertCount}
                        </span>
                      )}
                    </button>
                  );
                })}
              </div>
            )}

            {/* AI 业务助理快速入口（所有登录坐席与管理员可用） */}
            <div
              className={
                sidebarCollapsed
                  ? 'pt-2 border-t border-[#E2E8F0] dark:border-[#1E293B] w-full flex flex-col items-center'
                  : 'pt-1'
              }
            >
              {sidebarCollapsed ? (
                <button
                  type="button"
                  title="Sealo AI 业务助理"
                  onClick={toggleCopilot}
                  className={`w-10 h-10 rounded-xl flex items-center justify-center transition-all ${
                    copilotOpen
                      ? 'bg-[#2563EB] text-white shadow-md shadow-blue-500/25'
                      : 'bg-blue-50/90 dark:bg-[#17233B] text-[#2563EB] dark:text-[#60A5FA] border border-blue-200/80 dark:border-[#28354C] hover:bg-[#2563EB] hover:text-white'
                  }`}
                >
                  <Bot className="w-[18px] h-[18px]" />
                </button>
              ) : (
                <button
                  type="button"
                  onClick={toggleCopilot}
                  className={`w-full h-9 px-3 rounded-lg text-[13px] font-semibold flex items-center justify-between transition-all ${
                    copilotOpen
                      ? 'bg-[#2563EB] text-white shadow-sm'
                      : 'bg-gradient-to-r from-[#EFF6FF] to-indigo-50/80 dark:from-[#16223A] dark:to-[#1A2440] text-[#2563EB] dark:text-[#93C5FD] border border-[#BFDBFE] dark:border-[#28354C] hover:border-[#2563EB]'
                  }`}
                >
                  <span className="flex items-center gap-2 truncate">
                    <Bot className="w-4 h-4 shrink-0" />
                    <span className="truncate">AI 业务助理</span>
                  </span>
                  <span
                    className={`text-[10px] px-1.5 py-0.5 rounded font-medium ${
                      copilotOpen ? 'bg-white/20 text-white' : 'bg-[#2563EB]/10 text-[#2563EB] dark:text-[#93C5FD]'
                    }`}
                  >
                    Copilot
                  </span>
                </button>
              )}
            </div>
          </nav>
        </div>

        {/* 底部实时连接遥测与配额进度条 + 用户卡 */}
        {sidebarCollapsed ? (
          <div className="flex flex-col items-center gap-2">
            <button
              type="button"
              onClick={toggleTheme}
              className="w-9 h-9 rounded-xl text-[#64748B] hover:text-[#0F172A] dark:hover:text-white hover:bg-white/80 dark:hover:bg-[#1E293B] flex items-center justify-center transition-colors"
              title="切换深浅色主题"
            >
              {theme === 'dark' ? <Sun className="w-4 h-4" /> : <Moon className="w-4 h-4" />}
            </button>
            <button
              type="button"
              onClick={openProfileModal}
              className="w-9 h-9 rounded-xl text-[#64748B] hover:text-[#2563EB] dark:hover:text-[#60A5FA] hover:bg-white/80 dark:hover:bg-[#1E293B] flex items-center justify-center transition-colors"
              title="个人资料与修改密码"
            >
              <UserCog className="w-4 h-4" />
            </button>
            <button
              type="button"
              disabled={uploadingAvatar}
              onClick={() => avatarInputRef.current?.click()}
              title={`${user?.display_name || ''} (${wsConnected ? '在线' : '重连中'}) · 点击更换个人头像`}
              className="group/av relative inline-flex shrink-0 rounded-lg focus:outline-none"
            >
              <Avatar
                name={user?.display_name || user?.username || 'S'}
                src={user?.avatar_url}
                size="sm"
                online={wsConnected}
              />
              <span
                className={`absolute inset-0 rounded-lg bg-slate-900/55 text-white flex items-center justify-center transition-opacity pointer-events-none ${
                  uploadingAvatar ? 'opacity-100' : 'opacity-0 group-hover/av:opacity-100'
                }`}
              >
                {uploadingAvatar ? (
                  <Loader2 className="w-3.5 h-3.5 animate-spin" />
                ) : (
                  <Camera className="w-3.5 h-3.5" />
                )}
              </span>
            </button>
            <button
              type="button"
              onClick={logout}
              className="w-9 h-9 rounded-xl text-[#64748B] hover:text-rose-600 hover:bg-rose-50 dark:hover:bg-rose-950/40 flex items-center justify-center transition-colors"
              title="退出登录"
            >
              <LogOut className="w-4 h-4" />
            </button>
          </div>
        ) : (
          <div className="space-y-2.5">
            <div className="p-3 rounded-xl bg-white/80 dark:bg-[#121826]/90 border border-[#E2E8F0]/80 dark:border-[#222B3C] space-y-2.5">
              <div className="flex items-center justify-between text-xs">
                <span className="flex items-center gap-1.5 font-medium text-[#334155] dark:text-[#CBD5E1]">
                  <span
                    className={`w-2 h-2 rounded-full ${
                      wsConnected ? 'bg-emerald-500 animate-pulse' : 'bg-amber-500'
                    }`}
                  />
                  {wsConnected ? '实时审计流在线' : '正在重连服务'}
                </span>
              </div>

              <div className="grid grid-cols-2 gap-2 pt-2 border-t border-[#F1F5F9] dark:border-[#1E293B] text-[11.5px]">
                <div className="flex items-center justify-between text-[#64748B]">
                  <span>消息通道</span>
                  <span className="font-mono font-semibold text-[#0F172A] dark:text-[#E2E8F0]">
                    {stats.total_channels}
                  </span>
                </div>
                <div className="flex items-center justify-between text-[#64748B]">
                  <span>在岗坐席</span>
                  <span className="font-mono font-semibold text-[#0F172A] dark:text-[#E2E8F0]">
                    {stats.active_seats}
                  </span>
                </div>
              </div>
            </div>

            <div className="px-2.5 py-2 rounded-xl bg-white/90 dark:bg-[#121826] border border-[#E2E8F0]/90 dark:border-[#222B3C] flex items-center justify-between gap-2">
              <div className="flex items-center gap-2.5 min-w-0">
                <button
                  type="button"
                  disabled={uploadingAvatar}
                  onClick={() => avatarInputRef.current?.click()}
                  title="点击更换个人头像"
                  className="group/av relative inline-flex shrink-0 rounded-lg focus:outline-none"
                >
                  <Avatar
                    name={user?.display_name || user?.username || 'S'}
                    src={user?.avatar_url}
                    size="sm"
                    online={wsConnected}
                  />
                  <span
                    className={`absolute inset-0 rounded-lg bg-slate-900/55 text-white flex items-center justify-center transition-opacity pointer-events-none ${
                      uploadingAvatar ? 'opacity-100' : 'opacity-0 group-hover/av:opacity-100'
                    }`}
                  >
                    {uploadingAvatar ? (
                      <Loader2 className="w-3.5 h-3.5 animate-spin" />
                    ) : (
                      <Camera className="w-3.5 h-3.5" />
                    )}
                  </span>
                </button>
                <button
                  type="button"
                  onClick={openProfileModal}
                  title="点击修改个人姓名与登录密码"
                  className="group/prof min-w-0 text-left rounded-lg px-1 -mx-1 py-0.5 hover:bg-[#F8FAFC] dark:hover:bg-[#1A2233] transition-colors focus:outline-none"
                >
                  <div className="flex items-center gap-1 min-w-0">
                    <span className="text-[13px] font-semibold text-[#0F172A] dark:text-white truncate leading-tight">
                      {user?.display_name}
                    </span>
                    <Pencil className="w-3 h-3 text-[#94A3B8] group-hover/prof:text-[#2563EB] shrink-0 transition-colors" />
                  </div>
                  <div className="text-[11px] text-[#64748B] dark:text-[#94A3B8] leading-tight mt-0.5 truncate">
                    {user?.role === 'admin' ? '超级管理员' : '业务坐席'}
                  </div>
                </button>
              </div>

              <div className="flex items-center gap-0.5 shrink-0">
                <button
                  type="button"
                  onClick={toggleTheme}
                  className="p-1.5 rounded-lg text-[#64748B] hover:text-[#0F172A] dark:hover:text-white hover:bg-[#F1F5F9] dark:hover:bg-[#1E293B] transition-colors"
                  title="切换深浅色主题"
                >
                  {theme === 'dark' ? <Sun className="w-4 h-4" /> : <Moon className="w-4 h-4" />}
                </button>
                <button
                  type="button"
                  onClick={logout}
                  className="p-1.5 rounded-lg text-[#64748B] hover:text-rose-600 hover:bg-rose-50 dark:hover:bg-rose-950/40 transition-colors"
                  title="退出登录"
                >
                  <LogOut className="w-4 h-4" />
                </button>
              </div>
            </div>
          </div>
        )}
      </aside>

      {/* 右侧圆角内嵌工作台主画布 */}
      <main className="flex-1 my-2 mr-2 rounded-2xl bg-white dark:bg-[#121826] border border-[#E2E8F0] dark:border-[#222B3C] shadow-[0_1px_3px_rgba(15,23,42,0.04)] overflow-hidden flex flex-col min-w-0">
        {liveBannerAlert && user?.role === 'admin' && (
          <div className="px-5 py-2.5 bg-rose-600 text-white text-[13px] flex items-center justify-between gap-4 shrink-0">
            <div
              onClick={() => {
                setActiveTab('alerts');
                dismissBannerAlert();
              }}
              className="flex items-center gap-2.5 cursor-pointer min-w-0"
            >
              <span className="px-2 py-0.5 rounded bg-white/20 text-[11px] font-semibold whitespace-nowrap">
                实时高危警报
              </span>
              <span className="font-medium truncate">{liveBannerAlert.summary}</span>
              <span className="inline-flex items-center gap-0.5 underline underline-offset-2 text-xs whitespace-nowrap shrink-0">
                立即核查 <ArrowUpRight className="w-3.5 h-3.5" />
              </span>
            </div>
            <button
              type="button"
              onClick={dismissBannerAlert}
              className="p-1 hover:bg-white/20 rounded-md transition-colors shrink-0"
            >
              <X className="w-4 h-4" />
            </button>
          </div>
        )}

        <div className="flex-1 flex overflow-hidden min-h-0">
          <div className="flex-1 min-w-0 flex overflow-hidden">
            {activeTab === 'inbox' && <InboxThreeColumn />}
            {activeTab === 'dashboard' && user?.role === 'admin' && <BossDashboardPanel />}
            {activeTab === 'crm' && user?.role === 'admin' && <CustomerCrmPanel />}
            {activeTab === 'ai_service' && user?.role === 'admin' && <AICustomerServicePanel />}
            {activeTab === 'channels' && <ChannelsPanel />}
            {activeTab === 'alerts' && user?.role === 'admin' && <AlertsSimPanel />}
            {activeTab === 'seats' && user?.role === 'admin' && <TeamSeatsPanel />}
            {activeTab === 'dictionaries' && user?.role === 'admin' && <DictionarySettingsPanel />}
            {activeTab === 'settings' && user?.role === 'admin' && <SystemSettingsPanel />}
          </div>
          <CopilotDrawer />
        </div>
      </main>
      <DictionaryManagerModal />
      <Modal
        open={profileModalOpen}
        onClose={() => !savingProfile && setProfileModalOpen(false)}
        title="个人资料与密码设置"
        subtitle="修改您的工作台显示姓名、个人头像或登录密码"
      >
        <form onSubmit={handleSaveMyProfile} className="space-y-4">
          <div className="p-3.5 rounded-xl bg-[#F8FAFC] dark:bg-[#0D121D] border border-[#E2E8F0] dark:border-[#222B3C] flex items-center justify-between gap-3 flex-wrap">
            <div className="flex items-center gap-3 min-w-0">
              <Avatar
                name={selfDisplayName || user?.display_name || user?.username || 'S'}
                src={user?.avatar_url}
                size="lg"
                online={wsConnected}
              />
              <div className="min-w-0">
                <div className="flex items-center gap-2 flex-wrap">
                  <span className="text-sm font-semibold text-[#0F172A] dark:text-white truncate">
                    {selfDisplayName || user?.display_name}
                  </span>
                  <Badge variant={user?.role === 'admin' ? 'amber' : 'blue'}>
                    {user?.role === 'admin' ? '超级管理员' : '业务坐席'}
                  </Badge>
                </div>
                <div className="text-xs font-mono text-[#64748B] truncate mt-0.5">
                  @{user?.username}
                  {user?.group_name ? ` · ${user.group_name}` : ''}
                </div>
              </div>
            </div>
            <div className="flex items-center gap-2 shrink-0">
              <button
                type="button"
                disabled={uploadingAvatar}
                onClick={() => avatarInputRef.current?.click()}
                className="ui-btn-secondary h-8 px-2.5 text-xs"
              >
                {uploadingAvatar ? (
                  <Loader2 className="w-3.5 h-3.5 animate-spin" />
                ) : (
                  <Camera className="w-3.5 h-3.5" />
                )}
                <span>{uploadingAvatar ? '上传中...' : '更换头像'}</span>
              </button>
              {user?.has_custom_avatar && (
                <button
                  type="button"
                  onClick={handleDeleteMyAvatar}
                  className="ui-btn-secondary h-8 px-2.5 text-xs text-rose-600 hover:bg-rose-50 dark:hover:bg-rose-950/30"
                  title="移除自定义上传头像，回退为绑定私号或字母头像"
                >
                  <RotateCcw className="w-3.5 h-3.5" />
                  <span>恢复默认</span>
                </button>
              )}
            </div>
          </div>

          <div className="space-y-1.5">
            <label className="block text-[13px] font-medium text-[#334155] dark:text-[#CBD5E1]">
              个人显示姓名
            </label>
            <input
              type="text"
              required
              value={selfDisplayName}
              onChange={(e) => setSelfDisplayName(e.target.value)}
              placeholder="输入您的工作台显示姓名"
              className="w-full ui-input"
            />
          </div>

          <div className="pt-2 border-t border-[#E2E8F0] dark:border-[#222B3C] space-y-3.5">
            <div>
              <div className="text-[13px] font-semibold text-[#0F172A] dark:text-white">
                修改登录密码
              </div>
              <p className="text-xs text-[#64748B] dark:text-[#94A3B8] mt-0.5">
                不修改密码请将以下密码项留空
              </p>
            </div>

            <div className="space-y-1.5">
              <label className="block text-[13px] font-medium text-[#334155] dark:text-[#CBD5E1]">
                当前原密码
              </label>
              <input
                type="password"
                autoComplete="current-password"
                value={currentPassword}
                onChange={(e) => setCurrentPassword(e.target.value)}
                placeholder="修改密码时需验证当前原密码"
                className="w-full ui-input"
              />
            </div>

            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3.5">
              <div className="space-y-1.5">
                <label className="block text-[13px] font-medium text-[#334155] dark:text-[#CBD5E1]">
                  设置新密码 <span className="text-xs font-normal text-[#94A3B8]">(≥6 位)</span>
                </label>
                <input
                  type="password"
                  autoComplete="new-password"
                  value={newPassword}
                  onChange={(e) => setNewPassword(e.target.value)}
                  placeholder="输入新密码"
                  className="w-full ui-input"
                />
              </div>
              <div className="space-y-1.5">
                <label className="block text-[13px] font-medium text-[#334155] dark:text-[#CBD5E1]">
                  确认新密码
                </label>
                <input
                  type="password"
                  autoComplete="new-password"
                  value={confirmPassword}
                  onChange={(e) => setConfirmPassword(e.target.value)}
                  placeholder="再次输入新密码"
                  className="w-full ui-input"
                />
              </div>
            </div>
          </div>

          <div className="pt-2 flex items-center justify-end gap-2.5">
            <button
              type="button"
              disabled={savingProfile}
              onClick={() => setProfileModalOpen(false)}
              className="ui-btn-secondary"
            >
              取消
            </button>
            <button type="submit" disabled={savingProfile} className="ui-btn-primary">
              {savingProfile ? '正在保存...' : '保存个人设置'}
            </button>
          </div>
        </form>
      </Modal>
      <input
        ref={avatarInputRef}
        type="file"
        accept="image/png,image/jpeg,image/webp,image/gif"
        className="hidden"
        onChange={handleMyAvatarChange}
      />
    </div>
  );
};
