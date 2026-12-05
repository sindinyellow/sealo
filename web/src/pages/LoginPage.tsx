import React, { useState } from 'react';
import { Moon, Sun, ShieldCheck, Globe, Lock } from 'lucide-react';
import { apiFetch, User } from '../lib/api';
import { useAppStore } from '../stores/appStore';
import { SealoMark } from '../components/SealoMark';
import { Badge } from '../components/ui/Primitives';
import { toast } from '../components/ui/Toast';

export const LoginPage: React.FC = () => {
  const { companyName, theme, toggleTheme, setSession } = useAppStore();
  const [username, setUsername] = useState('admin');
  const [password, setPassword] = useState('');
  const [submitting, setSubmitting] = useState(false);

  const handleLogin = async (e: React.FormEvent) => {
    e.preventDefault();
    setSubmitting(true);
    try {
      const res = await apiFetch<{
        token: string;
        user: User;
        company_name: string;
      }>('/api/v1/auth/login', {
        method: 'POST',
        body: JSON.stringify({
          username: username.trim(),
          password,
        }),
      });
      toast.success(`欢迎回来，${res.user.display_name}`);
      setSession(res.token, res.user, res.company_name);
    } catch (err: any) {
      toast.error(err.message || '账号或密码不正确');
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div className="min-h-screen w-full flex flex-col justify-between bg-background text-foreground relative overflow-hidden">

      <header className="relative z-10 h-16 px-6 sm:px-10 max-w-6xl w-full mx-auto flex items-center justify-between">
        <div className="flex items-center gap-2.5">
          <SealoMark className="w-8 h-8" />
          <span className="font-serif text-[22px] tracking-[-0.01em] leading-none">Sealo</span>
          {companyName && (
            <>
              <span className="h-3.5 w-px bg-border" />
              <span className="text-[13.5px] text-muted-foreground font-medium">
                {companyName}
              </span>
            </>
          )}
        </div>

        <div className="flex items-center gap-2.5">
          <Badge variant="emerald" dot>
            开源版 · MIT
          </Badge>
          <button
            type="button"
            onClick={toggleTheme}
            className="ui-btn-secondary h-8 px-2.5 text-xs"
          >
            {theme === 'dark' ? <Sun className="w-3.5 h-3.5" /> : <Moon className="w-3.5 h-3.5" />}
          </button>
        </div>
      </header>

      <main className="relative z-10 flex-1 flex items-center justify-center px-4 py-8">
        <div className="w-full max-w-[410px] space-y-5">
          <div className="rounded-xl bg-card p-8 sm:p-10 space-y-7">
            <div className="space-y-1.5 text-center">
              <div className="flex justify-center mb-3">
                <SealoMark className="w-11 h-11" />
              </div>
              <h1 className="font-serif text-[30px] leading-[1.15] tracking-[-0.02em] font-normal text-foreground">
                登录至 {companyName || 'Sealo 工作台'}
              </h1>
              <p className="text-sm text-muted-foreground pt-1">
                请输入管理员或团队坐席凭证继续访问
              </p>
            </div>

            <form onSubmit={handleLogin} className="space-y-4">
              <div className="space-y-1.5">
                <label className="block text-[13px] font-medium text-body">
                  登录账号
                </label>
                <input
                  type="text"
                  required
                  autoFocus
                  value={username}
                  onChange={(e) => setUsername(e.target.value)}
                  className="w-full ui-input font-mono"
                />
              </div>

              <div className="space-y-1.5">
                <label className="block text-[13px] font-medium text-body">
                  登录密码
                </label>
                <input
                  type="password"
                  required
                  placeholder="输入登录密码"
                  value={password}
                  onChange={(e) => setPassword(e.target.value)}
                  className="w-full ui-input"
                />
              </div>

              <div className="pt-2">
                <button
                  type="submit"
                  disabled={submitting}
                  className="w-full ui-btn-primary h-10 text-sm"
                >
                  {submitting ? '正在登录...' : '登录工作台'}
                </button>
              </div>
            </form>
          </div>

          <div className="flex items-center justify-center gap-5 text-xs text-muted-foreground">
            <span className="flex items-center gap-1.5">
              <Lock className="w-3.5 h-3.5 text-muted-soft" /> 本地私有加密
            </span>
            <span className="flex items-center gap-1.5">
              <ShieldCheck className="w-3.5 h-3.5 text-muted-soft" /> DataScope 视野隔离
            </span>
            <span className="flex items-center gap-1.5">
              <Globe className="w-3.5 h-3.5 text-muted-soft" /> 多语种实时互译
            </span>
          </div>
        </div>
      </main>

      <footer className="relative z-10 h-12 flex items-center justify-center text-xs text-muted-soft">
        Sealo AI-SCRM Workspace
      </footer>
    </div>
  );
};
