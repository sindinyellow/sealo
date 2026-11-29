import React, { useEffect } from 'react';
import { useAppStore } from './stores/appStore';
import { SetupWizard } from './pages/SetupWizard';
import { LoginPage } from './pages/LoginPage';
import { WorkspaceLayout } from './pages/WorkspaceLayout';
import { SealoMark } from './components/SealoMark';
import { ToastViewport } from './components/ui/Toast';

export const App: React.FC = () => {
  const { loading, initialized, user, bootstrap } = useAppStore();

  useEffect(() => {
    bootstrap();
  }, [bootstrap]);

  if (loading) {
    return (
      <div className="min-h-screen flex flex-col items-center justify-center gap-3.5 bg-[#F3F5F9] dark:bg-[#0B0F19] text-[#64748B]">
        <SealoMark className="w-10 h-10 animate-pulse" />
        <span className="text-[13px] font-medium">正在连接 Sealo 工作空间...</span>
      </div>
    );
  }

  return (
    <>
      <ToastViewport />
      {!initialized ? <SetupWizard /> : !user ? <LoginPage /> : <WorkspaceLayout />}
    </>
  );
};
