import React, { useEffect, useRef, useState } from 'react';
import { UserPlus, Users, Shield, Search, Camera, RotateCcw, Loader2, Pencil } from 'lucide-react';
import { apiFetch, apiUpload, User } from '../lib/api';
import { useAppStore } from '../stores/appStore';
import { Avatar, Badge, Modal, SelectField, StatCard, Switch } from './ui/Primitives';
import { toast } from './ui/Toast';

export const TeamSeatsPanel: React.FC = () => {
  const { user: currentUser, eventTick, refreshMe } = useAppStore();
  const [users, setUsers] = useState<User[]>([]);
  const [query, setQuery] = useState('');

  const avatarInputRef = useRef<HTMLInputElement | null>(null);
  const uploadTargetIdRef = useRef<number | null>(null);
  const [uploadingUserId, setUploadingUserId] = useState<number | null>(null);

  const [createOpen, setCreateOpen] = useState(false);
  const [username, setUsername] = useState('');
  const [displayName, setDisplayName] = useState('');
  const [password, setPassword] = useState('');
  const [role, setRole] = useState<'agent' | 'admin'>('agent');
  const [groupName, setGroupName] = useState('');
  const [wecomUserId, setWecomUserId] = useState('');
  const [submitting, setSubmitting] = useState(false);

  const [editingUser, setEditingUser] = useState<User | null>(null);
  const [editUsername, setEditUsername] = useState('');
  const [editDisplayName, setEditDisplayName] = useState('');
  const [editRole, setEditRole] = useState<'agent' | 'admin'>('agent');
  const [editGroupName, setEditGroupName] = useState('');
  const [editWeComUserId, setEditWeComUserId] = useState('');
  const [editPassword, setEditPassword] = useState('');
  const [editIsActive, setEditIsActive] = useState(true);
  const [editSubmitting, setEditSubmitting] = useState(false);

  const loadUsers = async () => {
    try {
      const res = await apiFetch<{ users: User[] }>('/api/v1/users');
      setUsers(res.users);
    } catch (err: any) {
      toast.error(err.message);
    }
  };

  useEffect(() => {
    loadUsers();
  }, [eventTick]);

  const triggerAvatarPicker = (userId: number) => {
    uploadTargetIdRef.current = userId;
    avatarInputRef.current?.click();
  };

  const handleAvatarFileChange = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    const targetId = uploadTargetIdRef.current;
    if (!file || !targetId) return;
    if (file.size > 5 * 1024 * 1024) {
      toast.error('头像图片不能超过 5MB');
      e.target.value = '';
      return;
    }
    setUploadingUserId(targetId);
    try {
      const fd = new FormData();
      fd.append('file', file);
      const res = await apiUpload<{ user?: User }>(`/api/v1/users/${targetId}/avatar`, fd);
      if (res?.user) {
        setEditingUser((prev) => (prev && prev.id === res.user!.id ? res.user! : prev));
      }
      toast.success('成员头像已更新');
      await loadUsers();
      await refreshMe();
    } catch (err: any) {
      toast.error(err.message || '上传成员头像失败');
    } finally {
      setUploadingUserId(null);
      uploadTargetIdRef.current = null;
      e.target.value = '';
    }
  };

  const handleResetAvatar = async (target: User) => {
    try {
      const res = await apiFetch<{ user?: User }>(`/api/v1/users/${target.id}/avatar`, { method: 'DELETE' });
      if (res?.user) {
        setEditingUser((prev) => (prev && prev.id === res.user!.id ? res.user! : prev));
      }
      toast.info(`已清除「${target.display_name}」的自定义头像`);
      await loadUsers();
      await refreshMe();
    } catch (err: any) {
      toast.error(err.message || '恢复默认头像失败');
    }
  };

  const openEditModal = (u: User) => {
    setEditingUser(u);
    setEditUsername(u.username);
    setEditDisplayName(u.display_name);
    setEditRole(u.role === 'admin' ? 'admin' : 'agent');
    setEditGroupName(u.group_name || '');
    setEditWeComUserId(u.wecom_userid || '');
    setEditPassword('');
    setEditIsActive(u.is_active);
  };

  const handleEditSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!editingUser) return;
    const cleanUsername = editUsername.trim();
    const cleanDisplayName = editDisplayName.trim();
    if (!cleanUsername) {
      toast.error('登录用户名不能为空');
      return;
    }
    if (/\s/.test(cleanUsername)) {
      toast.error('登录用户名不能包含空格');
      return;
    }
    if (!cleanDisplayName) {
      toast.error('成员真实姓名不能为空');
      return;
    }
    if (editPassword !== '' && editPassword.length < 6) {
      toast.error('新密码长度至少 6 位');
      return;
    }

    setEditSubmitting(true);
    try {
      const payload: Record<string, any> = {
        username: cleanUsername,
        display_name: cleanDisplayName,
        role: editRole,
        group_name: editGroupName.trim(),
        wecom_userid: editWeComUserId.trim(),
      };
      if (editingUser.id !== currentUser?.id) {
        payload.is_active = editIsActive;
      }
      if (editPassword !== '') {
        payload.password = editPassword;
      }
      await apiFetch(`/api/v1/users/${editingUser.id}`, {
        method: 'PATCH',
        body: JSON.stringify(payload),
      });
      toast.success(`成员「${cleanDisplayName}」信息已更新`);
      setEditingUser(null);
      await loadUsers();
      await refreshMe();
    } catch (err: any) {
      toast.error(err.message || '更新成员信息失败');
    } finally {
      setEditSubmitting(false);
    }
  };

  const handleCreate = async (e: React.FormEvent) => {
    e.preventDefault();
    setSubmitting(true);
    try {
      await apiFetch('/api/v1/users', {
        method: 'POST',
        body: JSON.stringify({
          username,
          display_name: displayName,
          password,
          role,
          group_name: groupName.trim(),
          wecom_userid: wecomUserId.trim(),
        }),
      });
      setUsername('');
      setDisplayName('');
      setPassword('');
      setGroupName('');
      setWecomUserId('');
      setCreateOpen(false);
      toast.success(`成员坐席「${displayName}」已开通`);
      await loadUsers();
      await refreshMe();
    } catch (err: any) {
      toast.error(err.message);
    } finally {
      setSubmitting(false);
    }
  };

  const toggleActive = async (target: User, next: boolean) => {
    try {
      await apiFetch(`/api/v1/users/${target.id}`, {
        method: 'PATCH',
        body: JSON.stringify({ is_active: next }),
      });
      toast.info(next ? `已恢复「${target.display_name}」访问权限` : `已冻结「${target.display_name}」账号`);
      await loadUsers();
      await refreshMe();
    } catch (err: any) {
      toast.error(err.message);
    }
  };

  const activeCount = users.filter((u) => u.is_active).length;
  const adminCount = users.filter((u) => u.role === 'admin').length;
  const agentCount = users.filter((u) => u.role === 'agent').length;

  const q = query.trim().toLowerCase();
  const filtered = users.filter(
    (u) =>
      !q ||
      u.display_name.toLowerCase().includes(q) ||
      u.username.toLowerCase().includes(q) ||
      (u.group_name || '').toLowerCase().includes(q)
  );

  return (
    <div className="flex-1 flex flex-col h-full overflow-hidden bg-[#F8FAFC] dark:bg-[#0D121D]">
      <div className="h-[60px] px-7 border-b border-[#E2E8F0] dark:border-[#222B3C] bg-white dark:bg-[#121826] flex items-center justify-between gap-4 shrink-0">
        <div className="flex items-center gap-3">
          <h1 className="text-[16px] font-semibold text-[#0F172A] dark:text-white">
            团队成员坐席与权限隔离
          </h1>
          <Badge variant="neutral">在岗活跃 {activeCount} 人 · 不限坐席</Badge>
        </div>

        <button
          type="button"
          onClick={() => setCreateOpen(true)}
          className="ui-btn-primary h-9 px-4 text-xs"
        >
          <UserPlus className="w-4 h-4" />
          <span>开通新成员坐席</span>
        </button>
      </div>

      <div className="flex-1 overflow-y-auto px-7 py-6">
        <div className="max-w-5xl mx-auto space-y-6">
          <div className="grid grid-cols-1 sm:grid-cols-3 gap-4">
            <StatCard
              label="在岗活跃坐席"
              value={activeCount}
              hint="不限团队坐席规模，冻结离职员工即时阻断登录"
              tone="blue"
              icon={<Users className="w-4 h-4" />}
            />
            <StatCard
              label="超级管理员 (Admin)"
              value={adminCount}
              hint="全公司会话视野与风控审计权限"
              tone="amber"
              icon={<Shield className="w-4 h-4" />}
            />
            <StatCard
              label="一线业务坐席 (Agent)"
              value={agentCount}
              hint="严格隔离仅可见分配给本人的客户"
              tone="emerald"
              icon={<Users className="w-4 h-4" />}
            />
          </div>

          <div className="ui-card overflow-hidden">
            <div className="px-5 py-3.5 border-b border-[#E2E8F0] dark:border-[#222B3C] flex items-center justify-between gap-4">
              <span className="text-[14px] font-semibold text-[#0F172A] dark:text-white">
                组织成员名录
              </span>
              <div className="relative w-60">
                <Search className="w-3.5 h-3.5 text-[#94A3B8] absolute left-3 top-1/2 -translate-y-1/2 pointer-events-none" />
                <input
                  type="text"
                  value={query}
                  onChange={(e) => setQuery(e.target.value)}
                  placeholder="搜索姓名、账号或小组..."
                  className="w-full h-8 pl-8 pr-3 text-xs rounded-lg border border-[#CBD5E1]/90 dark:border-[#2A3548] bg-[#F8FAFC] dark:bg-[#0D121D] focus:outline-none focus:border-[#2563EB]"
                />
              </div>
            </div>

            <div className="divide-y divide-[#E2E8F0] dark:divide-[#222B3C]">
              {filtered.map((u) => (
                <div
                  key={u.id}
                  className="px-5 py-3.5 flex items-center justify-between gap-4 hover:bg-[#F8FAFC]/70 dark:hover:bg-[#161F30] transition-colors"
                >
                  <div className="flex items-center gap-3.5 min-w-0">
                    <button
                      type="button"
                      disabled={uploadingUserId === u.id}
                      onClick={() => triggerAvatarPicker(u.id)}
                      title="点击上传或更换成员头像"
                      className="group/av relative inline-flex shrink-0 rounded-xl focus:outline-none"
                    >
                      <Avatar
                        name={u.display_name || u.username}
                        src={u.avatar_url}
                        size="md"
                        online={u.is_active}
                      />
                      <span
                        className={`absolute inset-0 rounded-xl bg-slate-900/55 text-white flex items-center justify-center transition-opacity pointer-events-none ${
                          uploadingUserId === u.id ? 'opacity-100' : 'opacity-0 group-hover/av:opacity-100'
                        }`}
                      >
                        {uploadingUserId === u.id ? (
                          <Loader2 className="w-4 h-4 animate-spin" />
                        ) : (
                          <Camera className="w-4 h-4" />
                        )}
                      </span>
                    </button>
                    <div className="min-w-0">
                      <div className="flex items-center gap-2">
                        <span className="text-[14px] font-semibold text-[#0F172A] dark:text-white truncate">
                          {u.display_name}
                        </span>
                        <span className="font-mono text-xs text-[#64748B]">@{u.username}</span>
                        {u.group_name && (
                          <Badge variant="neutral" className="!px-1.5 !py-0 !text-[11px]">
                            {u.group_name}
                          </Badge>
                        )}
                        {u.wecom_userid && (
                          <Badge variant="emerald" className="!px-1.5 !py-0 !text-[11px] font-mono">
                            企微:{u.wecom_userid}
                          </Badge>
                        )}
                        {u.has_custom_avatar && (
                          <button
                            type="button"
                            onClick={() => handleResetAvatar(u)}
                            title="移除自定义上传头像，回退为绑定私号或字母头像"
                            className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded-md text-[11px] text-[#64748B] hover:text-rose-600 hover:bg-rose-50 dark:hover:bg-rose-950/35 transition-colors"
                          >
                            <RotateCcw className="w-3 h-3" />
                            <span>恢复默认</span>
                          </button>
                        )}
                      </div>
                      <div className="text-xs text-[#64748B] mt-0.5">
                        {u.role === 'admin'
                          ? '可查阅全公司所有通道会话、客户真实号码与风控日志'
                          : '仅可访问本人名下客户会话，受全局脱敏策略管控'}
                      </div>
                    </div>
                  </div>

                  <div className="flex items-center gap-3 shrink-0">
                    <Badge variant={u.role === 'admin' ? 'amber' : 'blue'}>
                      {u.role === 'admin' ? '老板 / 超管 (ALL)' : '业务坐席 (SELF)'}
                    </Badge>

                    {u.id !== currentUser?.id ? (
                      <div className="flex items-center gap-2">
                        <span className="text-xs text-[#64748B] w-10 text-right">
                          {u.is_active ? '在岗' : '已停用'}
                        </span>
                        <Switch
                          checked={u.is_active}
                          onChange={(next) => toggleActive(u, next)}
                          label="启用或停用成员账号"
                        />
                      </div>
                    ) : (
                      <Badge variant="emerald">当前登录</Badge>
                    )}

                    <button
                      type="button"
                      onClick={() => openEditModal(u)}
                      className="ui-btn-secondary h-8 px-2.5 text-xs"
                      title="编辑成员资料与权限"
                    >
                      <Pencil className="w-3.5 h-3.5" />
                      <span>编辑</span>
                    </button>
                  </div>
                </div>
              ))}
            </div>
          </div>
        </div>
      </div>

      {/* 开通新成员坐席弹窗 */}
      <Modal
        open={createOpen}
        onClose={() => setCreateOpen(false)}
        title="开通新团队成员账号"
        subtitle="新开通的业务坐席将自动加入公共主号轮询派单队列"
      >
        <form onSubmit={handleCreate} className="space-y-4">
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3.5">
            <div className="space-y-1.5">
              <label className="block text-[13px] font-medium text-[#334155] dark:text-[#CBD5E1]">
                登录用户名
              </label>
              <input
                type="text"
                required
                autoFocus
                placeholder="例如：sales01"
                value={username}
                onChange={(e) => setUsername(e.target.value)}
                className="w-full ui-input font-mono"
              />
            </div>

            <div className="space-y-1.5">
              <label className="block text-[13px] font-medium text-[#334155] dark:text-[#CBD5E1]">
                成员真实姓名
              </label>
              <input
                type="text"
                required
                placeholder="例如：李娜（外贸一部）"
                value={displayName}
                onChange={(e) => setDisplayName(e.target.value)}
                className="w-full ui-input"
              />
            </div>
          </div>

          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3.5">
            <div className="space-y-1.5">
              <label className="block text-[13px] font-medium text-[#334155] dark:text-[#CBD5E1]">
                初始登录密码 <span className="text-xs font-normal text-[#94A3B8]">(≥6位)</span>
              </label>
              <input
                type="password"
                required
                placeholder="设置初始密码"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                className="w-full ui-input"
              />
            </div>

            <div className="space-y-1.5">
              <label className="block text-[13px] font-medium text-[#334155] dark:text-[#CBD5E1]">
                角色与数据视野
              </label>
              <SelectField value={role} onChange={(e) => setRole(e.target.value as any)}>
                <option value="agent">一线业务坐席（仅本人客户）</option>
                <option value="admin">超级管理员（全公司视野）</option>
              </SelectField>
            </div>
          </div>

          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3.5">
            <div className="space-y-1.5">
              <label className="block text-[13px] font-medium text-[#334155] dark:text-[#CBD5E1]">
                所属销售小组 <span className="text-xs font-normal text-[#94A3B8]">（选填，用于归属树分组）</span>
              </label>
              <input
                type="text"
                placeholder="例如：to C 一组"
                value={groupName}
                onChange={(e) => setGroupName(e.target.value)}
                className="w-full ui-input"
              />
            </div>

            <div className="space-y-1.5">
              <label className="block text-[13px] font-medium text-[#334155] dark:text-[#CBD5E1]">
                企业微信成员账号 <span className="text-xs font-normal text-[#94A3B8]">（WeCom UserID，选填）</span>
              </label>
              <input
                type="text"
                placeholder="用于后续企业微信 AI 助理识别员工身份"
                value={wecomUserId}
                onChange={(e) => setWecomUserId(e.target.value)}
                className="w-full ui-input font-mono"
              />
            </div>
          </div>

          <div className="pt-2 flex items-center justify-end gap-2.5">
            <button
              type="button"
              onClick={() => setCreateOpen(false)}
              className="ui-btn-secondary"
            >
              取消
            </button>
            <button type="submit" disabled={submitting} className="ui-btn-primary">
              {submitting ? '正在创建...' : '确认开通坐席'}
            </button>
          </div>
        </form>
      </Modal>

      {/* 编辑成员信息弹窗 */}
      <Modal
        open={Boolean(editingUser)}
        onClose={() => !editSubmitting && setEditingUser(null)}
        title="编辑团队成员信息"
        subtitle={
          editingUser
            ? `修改「${editingUser.display_name}」(@${editingUser.username}) 的账号资料、权限与登录密码`
            : undefined
        }
      >
        {editingUser && (
          <form onSubmit={handleEditSubmit} className="space-y-4">
            <div className="p-3.5 rounded-xl bg-[#F8FAFC] dark:bg-[#0D121D] border border-[#E2E8F0] dark:border-[#222B3C] flex items-center justify-between gap-3 flex-wrap">
              <div className="flex items-center gap-3 min-w-0">
                <Avatar
                  name={editDisplayName || editingUser.display_name || editingUser.username}
                  src={editingUser.avatar_url}
                  size="lg"
                  online={editingUser.id === currentUser?.id ? true : editIsActive}
                />
                <div className="min-w-0">
                  <div className="text-sm font-semibold text-[#0F172A] dark:text-white truncate">
                    {editDisplayName || editingUser.display_name}
                  </div>
                  <div className="text-xs font-mono text-[#64748B] truncate">
                    @{editingUser.username} · ID #{editingUser.id}
                  </div>
                </div>
              </div>
              <div className="flex items-center gap-2 shrink-0">
                <button
                  type="button"
                  disabled={uploadingUserId === editingUser.id}
                  onClick={() => triggerAvatarPicker(editingUser.id)}
                  className="ui-btn-secondary h-8 px-2.5 text-xs"
                >
                  {uploadingUserId === editingUser.id ? (
                    <Loader2 className="w-3.5 h-3.5 animate-spin" />
                  ) : (
                    <Camera className="w-3.5 h-3.5" />
                  )}
                  <span>{uploadingUserId === editingUser.id ? '上传中...' : '更换头像'}</span>
                </button>
                {editingUser.has_custom_avatar && (
                  <button
                    type="button"
                    onClick={() => handleResetAvatar(editingUser)}
                    className="ui-btn-secondary h-8 px-2.5 text-xs text-rose-600 hover:bg-rose-50 dark:hover:bg-rose-950/30"
                    title="移除自定义上传头像，回退为绑定私号或字母头像"
                  >
                    <RotateCcw className="w-3.5 h-3.5" />
                    <span>恢复默认</span>
                  </button>
                )}
              </div>
            </div>

            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3.5">
              <div className="space-y-1.5">
                <label className="block text-[13px] font-medium text-[#334155] dark:text-[#CBD5E1]">
                  登录用户名 <span className="text-xs font-normal text-[#94A3B8]">(不可含空格)</span>
                </label>
                <input
                  type="text"
                  required
                  value={editUsername}
                  onChange={(e) => setEditUsername(e.target.value)}
                  placeholder="例如：sales01"
                  className="w-full ui-input font-mono"
                />
              </div>

              <div className="space-y-1.5">
                <label className="block text-[13px] font-medium text-[#334155] dark:text-[#CBD5E1]">
                  成员真实姓名
                </label>
                <input
                  type="text"
                  required
                  value={editDisplayName}
                  onChange={(e) => setEditDisplayName(e.target.value)}
                  placeholder="例如：李娜（外贸一部）"
                  className="w-full ui-input"
                />
              </div>
            </div>

            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3.5">
              <div className="space-y-1.5">
                <label className="block text-[13px] font-medium text-[#334155] dark:text-[#CBD5E1]">
                  角色与数据视野
                </label>
                <SelectField
                  value={editRole}
                  disabled={editingUser.id === currentUser?.id}
                  onChange={(e) => setEditRole(e.target.value as 'agent' | 'admin')}
                >
                  <option value="agent">一线业务坐席（仅本人客户）</option>
                  <option value="admin">超级管理员（全公司视野）</option>
                </SelectField>
                {editingUser.id === currentUser?.id && (
                  <p className="text-[11px] text-[#64748B]">
                    当前登录超管不可降级自身角色
                  </p>
                )}
              </div>

              <div className="space-y-1.5">
                <label className="block text-[13px] font-medium text-[#334155] dark:text-[#CBD5E1]">
                  所属销售小组 <span className="text-xs font-normal text-[#94A3B8]">（清空可移出分组）</span>
                </label>
                <input
                  type="text"
                  value={editGroupName}
                  onChange={(e) => setEditGroupName(e.target.value)}
                  placeholder="例如：to C 一组"
                  className="w-full ui-input"
                />
              </div>
            </div>

            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3.5">
              <div className="space-y-1.5">
                <label className="block text-[13px] font-medium text-[#334155] dark:text-[#CBD5E1]">
                  重置登录密码 <span className="text-xs font-normal text-[#94A3B8]">(选填，留空不变)</span>
                </label>
                <input
                  type="password"
                  autoComplete="new-password"
                  value={editPassword}
                  onChange={(e) => setEditPassword(e.target.value)}
                  placeholder="留空保持原密码不变（≥6 位）"
                  className="w-full ui-input"
                />
              </div>

              <div className="space-y-1.5">
                <label className="block text-[13px] font-medium text-[#334155] dark:text-[#CBD5E1]">
                  企业微信成员账号 <span className="text-xs font-normal text-[#94A3B8]">(WeCom UserID)</span>
                </label>
                <input
                  type="text"
                  value={editWeComUserId}
                  onChange={(e) => setEditWeComUserId(e.target.value)}
                  placeholder="用于后续接入企业微信 AI 助理身份映射"
                  className="w-full ui-input font-mono"
                />
              </div>
            </div>

            <div className="px-3.5 py-2.5 rounded-xl bg-[#F8FAFC] dark:bg-[#0D121D] border border-[#E2E8F0] dark:border-[#222B3C] flex items-center justify-between gap-4">
              <div>
                <div className="text-[13px] font-medium text-[#0F172A] dark:text-white">
                  账号在岗状态
                </div>
                <div className="text-[11.5px] text-[#64748B]">
                  {editingUser.id === currentUser?.id
                    ? '当前登录超管账号处于激活状态，不可停用自身'
                    : editIsActive
                    ? '在岗活跃，允许登录系统并参与坐席派单'
                    : '已冻结停用，即时阻断登录与 API 访问'}
                </div>
              </div>
              {editingUser.id === currentUser?.id ? (
                <Badge variant="emerald">当前登录中</Badge>
              ) : (
                <Switch
                  checked={editIsActive}
                  onChange={setEditIsActive}
                  label="账号在岗状态"
                />
              )}
            </div>

            <div className="pt-2 flex items-center justify-end gap-2.5">
              <button
                type="button"
                disabled={editSubmitting}
                onClick={() => setEditingUser(null)}
                className="ui-btn-secondary"
              >
                取消
              </button>
              <button type="submit" disabled={editSubmitting} className="ui-btn-primary">
                {editSubmitting ? '正在保存...' : '保存修改'}
              </button>
            </div>
          </form>
        )}
      </Modal>

      <input
        ref={avatarInputRef}
        type="file"
        accept="image/png,image/jpeg,image/webp,image/gif"
        className="hidden"
        onChange={handleAvatarFileChange}
      />
    </div>
  );
};
