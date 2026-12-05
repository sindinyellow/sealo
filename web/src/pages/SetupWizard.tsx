import React, { useState } from 'react';
import { Moon, Sun, ShieldCheck, Languages, Ban, CheckCheck } from 'lucide-react';
import { apiFetch, User } from '../lib/api';
import { useAppStore } from '../stores/appStore';
import { SealoMark } from '../components/SealoMark';
import { Avatar, Badge } from '../components/ui/Primitives';
import { toast } from '../components/ui/Toast';

export const SetupWizard: React.FC = () => {
  const { theme, toggleTheme, setSession } = useAppStore();
  const [companyName, setCompanyName] = useState('');
  const [displayName, setDisplayName] = useState('张总');
  const [username, setUsername] = useState('admin');
  const [password, setPassword] = useState('');
  const [confirmPwd, setConfirmPwd] = useState('');
  const [submitting, setSubmitting] = useState(false);

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (password.length < 6) {
      toast.error('管理员密码长度不能少于 6 位字符');
      return;
    }
    if (password !== confirmPwd) {
      toast.error('两次输入的密码不一致，请重新核对');
      return;
    }

    setSubmitting(true);
    try {
      const res = await apiFetch<{
        token: string;
        user: User;
        company_name: string;
      }>('/api/v1/bootstrap/init', {
        method: 'POST',
        body: JSON.stringify({
          company_name: companyName.trim(),
          username: username.trim(),
          display_name: displayName.trim(),
          password,
        }),
      });
      toast.success('企业工作空间初始化完成');
      setSession(res.token, res.user, res.company_name);
    } catch (err: any) {
      toast.error(err.message || '初始化失败');
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div className="min-h-screen w-full flex bg-background text-foreground">
      {/* 左栏：通透高留白配置区 */}
      <div className="flex-1 flex flex-col justify-between p-6 sm:p-10 lg:p-12">
        <div className="flex items-center justify-between">
          <div className="flex items-center gap-2.5">
            <SealoMark className="w-8 h-8" />
            <span className="font-serif text-[22px] tracking-[-0.01em] leading-none">Sealo</span>
            <Badge variant="emerald" dot>
              开源版 · MIT
            </Badge>
          </div>

          <button
            type="button"
            onClick={toggleTheme}
            className="ui-btn-secondary h-8 px-2.5 text-xs"
            title="切换深浅色主题"
          >
            {theme === 'dark' ? <Sun className="w-3.5 h-3.5" /> : <Moon className="w-3.5 h-3.5" />}
            <span>{theme === 'dark' ? '浅色' : '深色'}</span>
          </button>
        </div>

        <div className="w-full max-w-[420px] mx-auto my-auto py-8 space-y-6">
          <div className="space-y-2">
            <h1 className="font-serif text-[40px] leading-[1.1] tracking-[-0.02em] font-normal text-foreground">
              创建企业工作空间
            </h1>
            <p className="text-[15px] text-muted-foreground leading-relaxed">
              配置您的团队名称与超级管理员账号，所有聊天资产与白名单均加密存储于本地服务器。
            </p>
          </div>

          <form onSubmit={handleSubmit} className="space-y-4">
            <div className="space-y-1.5">
              <label className="block text-[13px] font-medium text-body">
                企业或外贸团队名称
              </label>
              <input
                type="text"
                required
                autoFocus
                placeholder="例如：深圳远航精密机械外贸部"
                value={companyName}
                onChange={(e) => setCompanyName(e.target.value)}
                className="w-full ui-input"
              />
            </div>

            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3.5">
              <div className="space-y-1.5">
                <label className="block text-[13px] font-medium text-body">
                  超管登录账号
                </label>
                <input
                  type="text"
                  required
                  value={username}
                  onChange={(e) => setUsername(e.target.value)}
                  className="w-full ui-input font-mono"
                />
              </div>

              <div className="space-y-1.5">
                <label className="block text-[13px] font-medium text-body">
                  超管显示姓名
                </label>
                <input
                  type="text"
                  required
                  value={displayName}
                  onChange={(e) => setDisplayName(e.target.value)}
                  className="w-full ui-input"
                />
              </div>
            </div>

            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3.5">
              <div className="space-y-1.5">
                <label className="block text-[13px] font-medium text-body">
                  登录密码 <span className="text-xs font-normal text-muted-soft">(≥6位)</span>
                </label>
                <input
                  type="password"
                  required
                  placeholder="设置登录密码"
                  value={password}
                  onChange={(e) => setPassword(e.target.value)}
                  className="w-full ui-input"
                />
              </div>

              <div className="space-y-1.5">
                <label className="block text-[13px] font-medium text-body">
                  确认密码
                </label>
                <input
                  type="password"
                  required
                  placeholder="再次输入密码"
                  value={confirmPwd}
                  onChange={(e) => setConfirmPwd(e.target.value)}
                  className="w-full ui-input"
                />
              </div>
            </div>

            <div className="pt-2">
              <button
                type="submit"
                disabled={submitting}
                className="w-full ui-btn-primary h-10 text-sm"
              >
                {submitting ? '正在初始化工作空间...' : '完成配置并进入工作台'}
              </button>
            </div>
          </form>
        </div>

        <div className="text-xs text-muted-soft flex items-center justify-between">
          <span>本地 SQLite WAL 高并发引擎已就绪</span>
          <span>100% 私有化数据主权</span>
        </div>
      </div>

      {/* 右栏：奶油卡片色块上的产品实景预览 */}
      <div className="hidden lg:flex lg:w-[52%] bg-card relative overflow-hidden items-center justify-center p-12">

        <div className="relative z-10 w-full max-w-[500px] space-y-6">
          <div className="space-y-2">
            <Badge variant="neutral" dot>
              外贸团队客户资产协同底座
            </Badge>
            <h2 className="font-serif text-[28px] leading-[1.2] tracking-[-0.01em] font-normal text-foreground">
              主号锁客自动派单，私号跟进全程留痕
            </h2>
            <p className="text-sm text-muted-foreground leading-relaxed">
              无需繁琐官方 API 审批，手机扫码即可接入多账号双语收件箱与收款账号防篡改风控盾。
            </p>
          </div>

          {/* 拟真微缩工作台窗口 */}
          <div className="rounded-xl bg-dark text-dark-fg overflow-hidden">
            <div className="h-11 px-4 border-b border-dark-elevated bg-dark-soft flex items-center justify-between">
              <div className="flex items-center gap-2.5">
                <Avatar name="Carlos Silva" size="xs" badge="BR" />
                <span className="text-xs font-semibold text-dark-fg">
                  Carlos Silva
                </span>
                <span className="text-[11px] font-mono text-dark-fg-soft">+55 11 ****-7788</span>
              </div>
              <Badge variant="emerald" dot>
                跨 2 号自动合流
              </Badge>
            </div>

            <div className="p-4 space-y-3">
              {/* 买家消息 */}
              <div className="flex items-start gap-2.5">
                <Avatar name="Carlos Silva" size="sm" />
                <div className="rounded-lg rounded-tl-sm bg-dark-elevated px-3.5 py-2.5 max-w-[360px] space-y-1.5">
                  <p className="text-xs text-dark-fg">
                    Olá! Podemos fechar 500 unidades hoje. Qual é a conta PayPal oficial?
                  </p>
                  <div className="pt-1.5 border-t border-white/10 flex items-start gap-1.5 text-xs text-dark-fg-soft">
                    <Languages className="w-3.5 h-3.5 shrink-0 mt-0.5" />
                    <span>您好！今天可以敲定 500 台订单，请问官方 PayPal 收款账号是多少？</span>
                  </div>
                </div>
              </div>

              {/* 坐席合规回复 */}
              <div className="ml-auto max-w-[340px] rounded-lg rounded-tr-sm bg-primary text-white px-3.5 py-2.5 space-y-1">
                <div className="flex items-center justify-between text-[10.5px] text-white/75">
                  <span>工作台 · 官网主号</span>
                  <CheckCheck className="w-3.5 h-3.5 text-white/75" />
                </div>
                <p className="text-xs leading-relaxed">
                  Perfeito! Nossa conta oficial verificada é finance@company.com.
                </p>
              </div>

              {/* 风控拦截示例 */}
              <div className="rounded-lg border border-destructive/40 bg-destructive/10 p-3 flex items-start gap-2.5">
                <Ban className="w-4 h-4 text-[#e07a7a] shrink-0 mt-0.5" />
                <div className="space-y-0.5">
                  <div className="text-xs font-semibold text-[#f0a3a3]">
                    Sealo Shield 已自动阻断非白名单收款账号
                  </div>
                  <div className="text-[11.5px] text-dark-fg-soft">
                    检测到未登记个人收款地址，已当场拦截发信并同步老板审计台。
                  </div>
                </div>
              </div>
            </div>

            <div className="px-4 py-2.5 bg-dark-soft border-t border-dark-elevated flex items-center justify-between text-[11.5px] text-dark-fg-soft">
              <span className="flex items-center gap-1.5">
                <ShieldCheck className="w-3.5 h-3.5 text-teal" />
                号码脱敏与防撤回固证已开启
              </span>
              <span className="font-mono">Socks5 一号一IP保护</span>
            </div>
          </div>
        </div>
      </div>
    </div>
  );
};
