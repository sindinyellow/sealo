import React, { useCallback, useEffect, useMemo, useState } from 'react';
import {
  ArrowRight,
  Bot,
  FlaskConical,
  HardDrive,
  ScrollText,
  Search,
  Shield,
  Sparkles,
  X,
} from 'lucide-react';
import { AIConfig, AIRunLog, apiFetch } from '../lib/api';
import { useAppStore } from '../stores/appStore';
import { Badge } from './ui/Primitives';
import { toast } from './ui/Toast';
import {
  FALLBACK_DEFAULT_AUTO_REPLY_PROMPT,
  OSSConfigView,
  OSSDraftState,
  SettingsNavGroup,
  SettingsSectionKey,
} from './settings/types';
import { WorkspaceSecuritySection } from './settings/WorkspaceSecuritySection';
import { TranslationLlmSection } from './settings/TranslationLlmSection';
import { AiAutoReplySection } from './settings/AiAutoReplySection';
import { OssStorageSection } from './settings/OssStorageSection';
import { SandboxSimSection } from './settings/SandboxSimSection';
import { AiAuditLogsSection, AuditLogProfileFilter } from './settings/AiAuditLogsSection';

interface SettingsApiRes {
  company_name: string;
  mask_contact_for_agent: boolean;
  outbound_translate_mode: 'preview' | 'direct';
  enable_sandbox_sim?: boolean;
  sim_channel_count?: number;
}

interface BaseSettingsSnapshot {
  companyName: string;
  maskContact: boolean;
  translateMode: 'preview' | 'direct';
  enableSandboxSim: boolean;
}

const INITIAL_OSS_DRAFT: OSSDraftState = {
  enabled: false,
  endpoint: '',
  internalEndpoint: '',
  bucket: '',
  accessKeyId: '',
  accessKeySecret: '',
  prefix: 'sealo/media',
  customDomain: '',
  signTtl: '3600',
};

export const SystemSettingsPanel: React.FC = () => {
  const { refreshMe, setActiveTab } = useAppStore();

  const [activeSection, setActiveSection] = useState<SettingsSectionKey>('workspace_security');
  const [navSearch, setNavSearch] = useState('');

  // 基础系统设置基线与草稿
  const [savedBaseSettings, setSavedBaseSettings] = useState<BaseSettingsSnapshot | null>(null);
  const [companyName, setCompanyName] = useState('');
  const [maskContact, setMaskContact] = useState(true);
  const [translateMode, setTranslateMode] = useState<'preview' | 'direct'>('preview');
  const [enableSandboxSim, setEnableSandboxSim] = useState(false);
  const [simChannelCount, setSimChannelCount] = useState(0);

  // AI 配置基线与草稿（翻译接口 + 自动回复策略）
  const [loadedAiConfig, setLoadedAiConfig] = useState<AIConfig | null>(null);
  const [defaultAutoReplyPrompt, setDefaultAutoReplyPrompt] = useState(
    FALLBACK_DEFAULT_AUTO_REPLY_PROMPT
  );
  const [aiEnabled, setAiEnabled] = useState(true);
  const [aiBaseUrl, setAiBaseUrl] = useState('https://api.deepseek.com/v1');
  const [aiModel, setAiModel] = useState('deepseek-chat');
  const [aiKey, setAiKey] = useState('');

  const [autoReplyEnabled, setAutoReplyEnabled] = useState(true);
  const [autoEnableNewLeads, setAutoEnableNewLeads] = useState(false);
  const [autoPauseOnHuman, setAutoPauseOnHuman] = useState(true);
  const [debounceSeconds, setDebounceSeconds] = useState(3);
  const [humanLikeReply, setHumanLikeReply] = useState(true);
  const [maxReplyBubbles, setMaxReplyBubbles] = useState(3);
  const [interBubbleDelayMs, setInterBubbleDelayMs] = useState(1200);
  const [companyPersona, setCompanyPersona] = useState('');
  const [knowledgeBase, setKnowledgeBase] = useState('');
  const [handoffRules, setHandoffRules] = useState('');
  const [autoReplySystemPrompt, setAutoReplySystemPrompt] = useState(
    FALLBACK_DEFAULT_AUTO_REPLY_PROMPT
  );

  // 阿里云 OSS 云存储基线与草稿
  const [ossDraft, setOssDraft] = useState<OSSDraftState>(INITIAL_OSS_DRAFT);
  const [savedOssDraft, setSavedOssDraft] = useState<OSSDraftState | null>(null);
  const [ossActive, setOssActive] = useState(false);
  const [ossSource, setOssSource] = useState<'database' | 'env' | 'none'>('none');
  const [ossHasSecret, setOssHasSecret] = useState(false);
  const [ossSecretPreview, setOssSecretPreview] = useState('');
  const [ossTestResult, setOssTestResult] = useState<{ ok: boolean; message: string } | null>(null);

  // AI 审计轨迹
  const [aiRuns, setAiRuns] = useState<AIRunLog[]>([]);
  const [loadingRuns, setLoadingRuns] = useState(false);
  const [logProfileFilter, setLogProfileFilter] = useState<AuditLogProfileFilter>('all');

  // 各模块独立提交状态
  const [savingWorkspaceSecurity, setSavingWorkspaceSecurity] = useState(false);
  const [savingTranslationLlm, setSavingTranslationLlm] = useState(false);
  const [savingAiAutoReply, setSavingAiAutoReply] = useState(false);
  const [savingOss, setSavingOss] = useState(false);
  const [testingOss, setTestingOss] = useState(false);
  const [clearingOssSecret, setClearingOssSecret] = useState(false);
  const [savingSandboxSim, setSavingSandboxSim] = useState(false);
  const [purgingSim, setPurgingSim] = useState(false);

  const applyOSSView = useCallback((cfg?: OSSConfigView) => {
    if (!cfg) return;
    const nextDraft: OSSDraftState = {
      enabled: Boolean(cfg.enabled),
      endpoint: cfg.endpoint || '',
      internalEndpoint: cfg.internal_endpoint || '',
      bucket: cfg.bucket || '',
      accessKeyId: cfg.access_key_id || '',
      accessKeySecret: '',
      prefix: cfg.prefix || 'sealo/media',
      customDomain: cfg.custom_domain || '',
      signTtl: cfg.sign_ttl_seconds ? String(cfg.sign_ttl_seconds) : '3600',
    };
    setOssActive(Boolean(cfg.active));
    setOssSource(cfg.config_source || 'none');
    setOssHasSecret(Boolean(cfg.has_access_key_secret));
    setOssSecretPreview(cfg.access_key_secret_preview || '');
    setOssDraft(nextDraft);
    setSavedOssDraft(nextDraft);
  }, []);

  const loadOSSConfig = useCallback(() => {
    apiFetch<{ oss_config: OSSConfigView }>('/api/v1/oss/config')
      .then((res) => applyOSSView(res.oss_config))
      .catch(() => {});
  }, [applyOSSView]);

  const loadSettings = useCallback(() => {
    apiFetch<SettingsApiRes>('/api/v1/settings')
      .then((res) => {
        const snapshot: BaseSettingsSnapshot = {
          companyName: res.company_name,
          maskContact: res.mask_contact_for_agent,
          translateMode: res.outbound_translate_mode,
          enableSandboxSim: Boolean(res.enable_sandbox_sim),
        };
        setSavedBaseSettings(snapshot);
        setCompanyName(snapshot.companyName);
        setMaskContact(snapshot.maskContact);
        setTranslateMode(snapshot.translateMode);
        setEnableSandboxSim(snapshot.enableSandboxSim);
        setSimChannelCount(res.sim_channel_count || 0);
      })
      .catch(() => {});
  }, []);

  const syncTranslationLlmFromConfig = useCallback((cfg: AIConfig) => {
    setAiEnabled(cfg.enabled);
    setAiBaseUrl(cfg.base_url);
    setAiModel(cfg.model);
    setAiKey(cfg.api_key);
  }, []);

  const syncAiAutoReplyFromConfig = useCallback((cfg: AIConfig, defPrompt: string) => {
    setAutoReplyEnabled(cfg.auto_reply_enabled ?? true);
    setAutoEnableNewLeads(Boolean(cfg.auto_enable_new_leads));
    setAutoPauseOnHuman(cfg.auto_pause_on_human ?? true);
    setDebounceSeconds(cfg.debounce_seconds ?? 3);
    setHumanLikeReply(cfg.human_like_reply ?? true);
    setMaxReplyBubbles(cfg.max_reply_bubbles ?? 3);
    setInterBubbleDelayMs(cfg.inter_bubble_delay_ms ?? 1200);
    setCompanyPersona(cfg.company_persona || '');
    setKnowledgeBase(cfg.knowledge_base || '');
    setHandoffRules(cfg.handoff_rules || '');
    setAutoReplySystemPrompt(cfg.auto_reply_system_prompt?.trim() || defPrompt);
  }, []);

  const applyAIConfigResponse = useCallback(
    (
      res: {
        ai_config?: AIConfig;
        default_auto_reply_system_prompt?: string;
      },
      scope: 'all' | 'translation_llm' | 'ai_autoreply' = 'all'
    ) => {
      const defPrompt =
        res.default_auto_reply_system_prompt?.trim() || FALLBACK_DEFAULT_AUTO_REPLY_PROMPT;
      setDefaultAutoReplyPrompt(defPrompt);
      if (res.ai_config) {
        setLoadedAiConfig(res.ai_config);
        if (scope === 'all' || scope === 'translation_llm') {
          syncTranslationLlmFromConfig(res.ai_config);
        }
        if (scope === 'all' || scope === 'ai_autoreply') {
          syncAiAutoReplyFromConfig(res.ai_config, defPrompt);
        }
      }
    },
    [syncAiAutoReplyFromConfig, syncTranslationLlmFromConfig]
  );

  const loadAIRuns = useCallback((profile: AuditLogProfileFilter) => {
    setLoadingRuns(true);
    const query =
      profile === 'all' ? 'limit=30' : `limit=30&profile=${encodeURIComponent(profile)}`;
    apiFetch<{ runs: AIRunLog[] }>(`/api/v1/ai/runs?${query}`)
      .then((res) => setAiRuns(res.runs || []))
      .catch(() => {})
      .finally(() => setLoadingRuns(false));
  }, []);

  useEffect(() => {
    loadSettings();
    loadOSSConfig();

    apiFetch<{ ai_config: AIConfig; default_auto_reply_system_prompt?: string }>('/api/v1/ai/config')
      .then((res) => applyAIConfigResponse(res, 'all'))
      .catch(() => {});
  }, [applyAIConfigResponse, loadOSSConfig, loadSettings]);

  useEffect(() => {
    loadAIRuns(logProfileFilter);
  }, [loadAIRuns, logProfileFilter]);

  const handleSelectSection = (key: SettingsSectionKey) => {
    setActiveSection(key);
    if (key === 'ai_audit_logs') {
      loadAIRuns(logProfileFilter);
    }
  };

  // --- Dirty checks ---
  const workspaceSecurityDirty = useMemo(() => {
    if (!savedBaseSettings) return false;
    return (
      companyName !== savedBaseSettings.companyName ||
      maskContact !== savedBaseSettings.maskContact
    );
  }, [companyName, maskContact, savedBaseSettings]);

  const translationLlmDirty = useMemo(() => {
    if (!savedBaseSettings || !loadedAiConfig) return false;
    return (
      translateMode !== savedBaseSettings.translateMode ||
      aiEnabled !== loadedAiConfig.enabled ||
      aiBaseUrl !== loadedAiConfig.base_url ||
      aiModel !== loadedAiConfig.model ||
      aiKey !== loadedAiConfig.api_key
    );
  }, [aiBaseUrl, aiEnabled, aiKey, aiModel, loadedAiConfig, savedBaseSettings, translateMode]);

  const aiAutoReplyDirty = useMemo(() => {
    if (!loadedAiConfig) return false;
    const basePrompt =
      loadedAiConfig.auto_reply_system_prompt?.trim() || defaultAutoReplyPrompt;
    return (
      autoReplyEnabled !== (loadedAiConfig.auto_reply_enabled ?? true) ||
      autoEnableNewLeads !== Boolean(loadedAiConfig.auto_enable_new_leads) ||
      autoPauseOnHuman !== (loadedAiConfig.auto_pause_on_human ?? true) ||
      Number(debounceSeconds) !== (loadedAiConfig.debounce_seconds ?? 3) ||
      humanLikeReply !== (loadedAiConfig.human_like_reply ?? true) ||
      Number(maxReplyBubbles) !== (loadedAiConfig.max_reply_bubbles ?? 3) ||
      Number(interBubbleDelayMs) !== (loadedAiConfig.inter_bubble_delay_ms ?? 1200) ||
      companyPersona !== (loadedAiConfig.company_persona || '') ||
      knowledgeBase !== (loadedAiConfig.knowledge_base || '') ||
      handoffRules !== (loadedAiConfig.handoff_rules || '') ||
      autoReplySystemPrompt !== basePrompt
    );
  }, [
    autoEnableNewLeads,
    autoPauseOnHuman,
    autoReplyEnabled,
    autoReplySystemPrompt,
    companyPersona,
    debounceSeconds,
    defaultAutoReplyPrompt,
    handoffRules,
    humanLikeReply,
    interBubbleDelayMs,
    knowledgeBase,
    loadedAiConfig,
    maxReplyBubbles,
  ]);

  const ossDirty = useMemo(() => {
    if (!savedOssDraft) return false;
    return JSON.stringify(ossDraft) !== JSON.stringify(savedOssDraft);
  }, [ossDraft, savedOssDraft]);

  const sandboxSimDirty = useMemo(() => {
    if (!savedBaseSettings) return false;
    return enableSandboxSim !== savedBaseSettings.enableSandboxSim;
  }, [enableSandboxSim, savedBaseSettings]);

  const dirtyCount =
    (workspaceSecurityDirty ? 1 : 0) +
    (translationLlmDirty ? 1 : 0) +
    (aiAutoReplyDirty ? 1 : 0) +
    (ossDirty ? 1 : 0) +
    (sandboxSimDirty ? 1 : 0);

  // --- Module reset handlers ---
  const resetWorkspaceSecurity = () => {
    if (!savedBaseSettings) return;
    setCompanyName(savedBaseSettings.companyName);
    setMaskContact(savedBaseSettings.maskContact);
  };

  const resetTranslationLlm = () => {
    if (savedBaseSettings) {
      setTranslateMode(savedBaseSettings.translateMode);
    }
    if (loadedAiConfig) {
      syncTranslationLlmFromConfig(loadedAiConfig);
    }
  };

  const resetAiAutoReply = () => {
    if (!loadedAiConfig) return;
    syncAiAutoReplyFromConfig(loadedAiConfig, defaultAutoReplyPrompt);
  };

  const resetOssDraft = () => {
    if (!savedOssDraft) return;
    setOssDraft({ ...savedOssDraft });
    setOssTestResult(null);
  };

  const resetSandboxSim = () => {
    if (!savedBaseSettings) return;
    setEnableSandboxSim(savedBaseSettings.enableSandboxSim);
  };

  // --- Module save / action handlers (isolated so sibling drafts are preserved) ---
  const handleSaveWorkspaceSecurity = async () => {
    const cleanCompany = companyName.trim();
    if (!cleanCompany) {
      toast.error('企业工作空间名称不能为空');
      return;
    }
    setSavingWorkspaceSecurity(true);
    try {
      const res = await apiFetch<SettingsApiRes>('/api/v1/settings', {
        method: 'PUT',
        body: JSON.stringify({
          company_name: cleanCompany,
          mask_contact_for_agent: maskContact,
        }),
      });
      setCompanyName(res.company_name);
      setMaskContact(res.mask_contact_for_agent);
      setSavedBaseSettings((prev) =>
        prev
          ? {
              ...prev,
              companyName: res.company_name,
              maskContact: res.mask_contact_for_agent,
            }
          : {
              companyName: res.company_name,
              maskContact: res.mask_contact_for_agent,
              translateMode: res.outbound_translate_mode,
              enableSandboxSim: Boolean(res.enable_sandbox_sim),
            }
      );
      await refreshMe();
      toast.success('企业空间与客户脱敏设置已保存');
    } catch (err: any) {
      toast.error(err.message || '保存安全设置失败');
    } finally {
      setSavingWorkspaceSecurity(false);
    }
  };

  const handleSaveTranslationLlm = async () => {
    setSavingTranslationLlm(true);
    try {
      const settingsRes = await apiFetch<SettingsApiRes>('/api/v1/settings', {
        method: 'PUT',
        body: JSON.stringify({
          outbound_translate_mode: translateMode,
        }),
      });
      const aiRes = await apiFetch<{
        ai_config: AIConfig;
        default_auto_reply_system_prompt?: string;
      }>('/api/v1/ai/config', {
        method: 'PUT',
        body: JSON.stringify({
          ...(loadedAiConfig || {}),
          enabled: aiEnabled,
          base_url: aiBaseUrl,
          model: aiModel,
          api_key: aiKey,
        }),
      });
      setTranslateMode(settingsRes.outbound_translate_mode);
      setSavedBaseSettings((prev) =>
        prev
          ? { ...prev, translateMode: settingsRes.outbound_translate_mode }
          : {
              companyName: settingsRes.company_name,
              maskContact: settingsRes.mask_contact_for_agent,
              translateMode: settingsRes.outbound_translate_mode,
              enableSandboxSim: Boolean(settingsRes.enable_sandbox_sim),
            }
      );
      applyAIConfigResponse(aiRes, 'translation_llm');
      toast.success('翻译交互与大模型接口配置已保存');
    } catch (err: any) {
      toast.error(err.message || '保存翻译配置失败');
    } finally {
      setSavingTranslationLlm(false);
    }
  };

  const handleSaveAiAutoReply = async () => {
    setSavingAiAutoReply(true);
    try {
      const clampedDebounce = Math.max(0, Math.min(30, Number(debounceSeconds) || 0));
      const clampedMaxBubbles = Math.max(1, Math.min(4, Number(maxReplyBubbles) || 3));
      const clampedInterDelay = Math.max(0, Math.min(8000, Number(interBubbleDelayMs) || 0));
      const aiRes = await apiFetch<{
        ai_config: AIConfig;
        default_auto_reply_system_prompt?: string;
      }>('/api/v1/ai/config', {
        method: 'PUT',
        body: JSON.stringify({
          ...(loadedAiConfig || {}),
          auto_reply_enabled: autoReplyEnabled,
          auto_enable_new_leads: autoEnableNewLeads,
          auto_pause_on_human: autoPauseOnHuman,
          debounce_seconds: clampedDebounce,
          human_like_reply: humanLikeReply,
          max_reply_bubbles: clampedMaxBubbles,
          inter_bubble_delay_ms: clampedInterDelay,
          company_persona: companyPersona,
          knowledge_base: knowledgeBase,
          handoff_rules: handoffRules,
          auto_reply_system_prompt: autoReplySystemPrompt,
        }),
      });
      applyAIConfigResponse(aiRes, 'ai_autoreply');
      toast.success('AI 自动回复托管策略已保存');
    } catch (err: any) {
      toast.error(err.message || '保存托管策略失败');
    } finally {
      setSavingAiAutoReply(false);
    }
  };

  const buildOSSPayload = () => ({
    enabled: ossDraft.enabled,
    endpoint: ossDraft.endpoint.trim(),
    internal_endpoint: ossDraft.internalEndpoint.trim(),
    bucket: ossDraft.bucket.trim(),
    access_key_id: ossDraft.accessKeyId.trim(),
    ...(ossDraft.accessKeySecret.trim()
      ? { access_key_secret: ossDraft.accessKeySecret.trim() }
      : {}),
    prefix: ossDraft.prefix.trim() || 'sealo/media',
    custom_domain: ossDraft.customDomain.trim(),
    sign_ttl_seconds: Number(ossDraft.signTtl.trim()) || 3600,
  });

  const handleSaveOSSConfig = async () => {
    setSavingOss(true);
    try {
      const res = await apiFetch<{ oss_config: OSSConfigView; message: string }>(
        '/api/v1/oss/config',
        {
          method: 'PUT',
          body: JSON.stringify(buildOSSPayload()),
        }
      );
      applyOSSView(res.oss_config);
      toast.success(res.message || '阿里云 OSS 配置已保存');
    } catch (err: any) {
      toast.error(err.message || '保存阿里云 OSS 配置失败');
    } finally {
      setSavingOss(false);
    }
  };

  const handleTestOSSConfig = async () => {
    setTestingOss(true);
    setOssTestResult(null);
    try {
      const res = await apiFetch<{ ok: boolean; message: string }>('/api/v1/oss/test', {
        method: 'POST',
        body: JSON.stringify(buildOSSPayload()),
      });
      const msg = res.message || '阿里云 OSS 连通性校验通过';
      setOssTestResult({ ok: true, message: msg });
      toast.success(msg);
    } catch (err: any) {
      const msg = err.message || '阿里云 OSS 连通性测试失败';
      setOssTestResult({ ok: false, message: msg });
      toast.error(msg);
    } finally {
      setTestingOss(false);
    }
  };

  const handleClearOSSSecret = async () => {
    setClearingOssSecret(true);
    try {
      const res = await apiFetch<{ oss_config: OSSConfigView }>('/api/v1/oss/config', {
        method: 'PUT',
        body: JSON.stringify({ access_key_secret: '__CLEAR__', enabled: false }),
      });
      applyOSSView(res.oss_config);
      setOssTestResult(null);
      toast.success('已清除已存 OSS AccessKey Secret');
    } catch (err: any) {
      toast.error(err.message || '清除失败');
    } finally {
      setClearingOssSecret(false);
    }
  };

  const handleSaveSandboxSim = async () => {
    setSavingSandboxSim(true);
    try {
      const res = await apiFetch<SettingsApiRes>('/api/v1/settings', {
        method: 'PUT',
        body: JSON.stringify({
          enable_sandbox_sim: enableSandboxSim,
        }),
      });
      const enabled = Boolean(res.enable_sandbox_sim);
      setEnableSandboxSim(enabled);
      setSimChannelCount(res.sim_channel_count || 0);
      setSavedBaseSettings((prev) =>
        prev
          ? { ...prev, enableSandboxSim: enabled }
          : {
              companyName: res.company_name,
              maskContact: res.mask_contact_for_agent,
              translateMode: res.outbound_translate_mode,
              enableSandboxSim: enabled,
            }
      );
      await refreshMe();
      toast.success(enabled ? '演练沙盘与模拟通道已开启' : '演练沙盘与模拟通道已关闭');
    } catch (err: any) {
      toast.error(err.message || '保存沙盘配置失败');
    } finally {
      setSavingSandboxSim(false);
    }
  };

  const handlePurgeSimulation = async (): Promise<boolean> => {
    setPurgingSim(true);
    try {
      const res = await apiFetch<{
        purged_channels: number;
        purged_contacts: number;
        message: string;
      }>('/api/v1/sim/purge', { method: 'DELETE' });
      const latestSettings = await apiFetch<SettingsApiRes>('/api/v1/settings');
      setSimChannelCount(latestSettings.sim_channel_count || 0);
      await refreshMe();
      toast.success(res.message || '已彻底清理模拟通道与测试会话');
      return true;
    } catch (err: any) {
      toast.error(err.message || '清理模拟数据失败');
      return false;
    } finally {
      setPurgingSim(false);
    }
  };

  const handleChangeOssField = <K extends keyof OSSDraftState>(
    field: K,
    value: OSSDraftState[K]
  ) => {
    setOssDraft((prev) => ({ ...prev, [field]: value }));
  };

  // --- Navigation tree ---
  const settingsGroups: SettingsNavGroup[] = useMemo(
    () => [
      {
        groupTitle: '安全与合规',
        items: [
          {
            key: 'workspace_security',
            title: '空间与防飞单脱敏',
            subtitle: '工作空间名称与号码脱敏',
            statusLabel: maskContact ? '已脱敏' : '未脱敏',
            dirty: workspaceSecurityDirty,
            keywords: '空间 公司名称 安全 脱敏 手机号 邮箱 防飞单 mask workspace',
            icon: <Shield className="w-4 h-4" />,
            iconBgClass:
              'bg-emerald-50 dark:bg-emerald-950/50 text-emerald-600 dark:text-emerald-400',
          },
        ],
      },
      {
        groupTitle: 'AI 与翻译引擎',
        items: [
          {
            key: 'translation_llm',
            title: '翻译与大模型接口',
            subtitle: '出站模式与 OpenAI/DeepSeek',
            statusLabel: aiEnabled ? '已启用' : '已停用',
            dirty: translationLlmDirty,
            keywords: '翻译 模型 openai deepseek api key base url 出站 预览',
            icon: <Sparkles className="w-4 h-4" />,
            iconBgClass:
              'bg-[#EFF6FF] dark:bg-[#1E3A8A]/40 text-[#2563EB] dark:text-[#60A5FA]',
          },
          {
            key: 'ai_autoreply',
            title: 'AI 自动回复策略',
            subtitle: '托管开关、人设与提示词',
            statusLabel: autoReplyEnabled ? '托管开' : '托管关',
            dirty: aiAutoReplyDirty,
            keywords: '自动回复 托管 客服 人设 知识库 转人工 prompt 防抖',
            icon: <Bot className="w-4 h-4" />,
            iconBgClass:
              'bg-emerald-50 dark:bg-emerald-950/50 text-emerald-600 dark:text-emerald-400',
          },
        ],
      },
      {
        groupTitle: '存储与基础设施',
        items: [
          {
            key: 'oss_storage',
            title: '阿里云 OSS 存储',
            subtitle: '媒体归档、CDN 与密钥',
            statusLabel: ossActive ? 'OSS' : '本地',
            dirty: ossDirty,
            keywords: 'oss 阿里云 存储 媒体 附件 bucket endpoint cdn accesskey',
            icon: <HardDrive className="w-4 h-4" />,
            iconBgClass: 'bg-sky-50 dark:bg-sky-950/50 text-sky-600 dark:text-sky-400',
          },
        ],
      },
      {
        groupTitle: '调试与审计',
        items: [
          {
            key: 'sandbox_sim',
            title: '演练沙盘与清理',
            subtitle: '模拟通道开关与残留清理',
            statusLabel: enableSandboxSim ? '已开启' : '关闭',
            dirty: sandboxSimDirty,
            keywords: '沙盘 模拟 测试 通道 清理 sandbox sim',
            icon: <FlaskConical className="w-4 h-4" />,
            iconBgClass:
              'bg-amber-50 dark:bg-amber-950/50 text-amber-600 dark:text-amber-400',
          },
          {
            key: 'ai_audit_logs',
            title: 'AI 审计轨迹',
            subtitle: '运行日志与提示词快照',
            statusLabel: String(aiRuns.length),
            dirty: false,
            keywords: '审计 日志 轨迹 copilot prompt tool 运行记录 logs',
            icon: <ScrollText className="w-4 h-4" />,
            iconBgClass:
              'bg-indigo-50 dark:bg-indigo-950/45 text-indigo-600 dark:text-indigo-400',
          },
        ],
      },
    ],
    [
      aiAutoReplyDirty,
      aiEnabled,
      aiRuns.length,
      autoReplyEnabled,
      enableSandboxSim,
      maskContact,
      ossActive,
      ossDirty,
      sandboxSimDirty,
      translationLlmDirty,
      workspaceSecurityDirty,
    ]
  );

  const filteredGroups = useMemo(() => {
    const q = navSearch.trim().toLowerCase();
    if (!q) return settingsGroups;
    return settingsGroups
      .map((grp) => ({
        ...grp,
        items: grp.items.filter(
          (item) =>
            item.title.toLowerCase().includes(q) ||
            item.subtitle.toLowerCase().includes(q) ||
            item.keywords.toLowerCase().includes(q) ||
            grp.groupTitle.toLowerCase().includes(q)
        ),
      }))
      .filter((grp) => grp.items.length > 0);
  }, [navSearch, settingsGroups]);

  return (
    <div className="flex-1 flex flex-col h-full overflow-hidden bg-[#F8FAFC] dark:bg-[#0D121D]">
      {/* 顶栏 */}
      <div className="h-[60px] px-7 border-b border-[#E2E8F0] dark:border-[#222B3C] bg-white dark:bg-[#121826] flex items-center justify-between gap-4 shrink-0">
        <div className="flex items-center gap-3 min-w-0">
          <h1 className="text-[16px] font-semibold text-[#0F172A] dark:text-white truncate">
            安全与系统设置
          </h1>
          <Badge variant="emerald" dot className="hidden sm:inline-flex">
            全功能开源版 · 无限制
          </Badge>
        </div>

        <button
          type="button"
          onClick={() => setActiveTab('inbox')}
          className="ui-btn-secondary h-[34px] px-3.5 text-xs shrink-0"
        >
          <span>返回统一收件箱</span>
          <ArrowRight className="w-3.5 h-3.5" />
        </button>
      </div>

      {/* 主体：左侧二级系统设置目录 + 右侧单模块聚焦工作区 */}
      <div className="flex-1 flex flex-col md:flex-row overflow-hidden">
        {/* 左侧二级分类导航栏 */}
        <aside className="w-full md:w-[256px] max-h-[42vh] md:max-h-none shrink-0 border-b md:border-b-0 md:border-r border-[#E2E8F0] dark:border-[#222B3C] bg-white dark:bg-[#121826] flex flex-col overflow-hidden">
          <div className="p-3 border-b border-[#F1F5F9] dark:border-[#1E293B]">
            <div className="relative">
              <Search className="w-3.5 h-3.5 text-[#94A3B8] absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none" />
              <input
                type="text"
                value={navSearch}
                onChange={(e) => setNavSearch(e.target.value)}
                placeholder="搜索设置项或功能..."
                className="w-full h-8 pl-8 pr-7 rounded-lg text-xs bg-[#F8FAFC] dark:bg-[#0D121D] border border-[#E2E8F0] dark:border-[#243047] text-[#0F172A] dark:text-white placeholder:text-[#94A3B8] focus:outline-none focus:border-[#2563EB]"
              />
              {navSearch && (
                <button
                  type="button"
                  onClick={() => setNavSearch('')}
                  title="清空搜索"
                  className="absolute right-2 top-1/2 -translate-y-1/2 text-[#94A3B8] hover:text-[#0F172A] dark:hover:text-white"
                >
                  <X className="w-3.5 h-3.5" />
                </button>
              )}
            </div>
          </div>

          <nav className="flex-1 overflow-y-auto px-3 py-3 space-y-4">
            {filteredGroups.map((group) => (
              <div key={group.groupTitle} className="space-y-1.5">
                <div className="px-2 text-[11px] font-semibold tracking-wide text-[#94A3B8] dark:text-[#64748B]">
                  {group.groupTitle}
                </div>
                <div className="space-y-1">
                  {group.items.map((item) => {
                    const isActive = activeSection === item.key;
                    return (
                      <button
                        key={item.key}
                        type="button"
                        onClick={() => handleSelectSection(item.key)}
                        className={`w-full text-left px-2.5 py-2.5 rounded-xl border transition-all flex items-center gap-2.5 ${
                          isActive
                            ? 'bg-[#EFF6FF] dark:bg-[#1E3A8A]/35 border-[#BFDBFE] dark:border-[#2563EB]/50 shadow-[0_1px_2px_rgba(37,99,235,0.06)]'
                            : 'bg-transparent border-transparent hover:bg-[#F8FAFC] dark:hover:bg-[#161F30]'
                        }`}
                      >
                        <div
                          className={`w-8 h-8 rounded-lg flex items-center justify-center shrink-0 ${item.iconBgClass}`}
                        >
                          {item.icon}
                        </div>
                        <div className="min-w-0 flex-1">
                          <div className="flex items-center justify-between gap-1.5">
                            <span
                              className={`text-[13px] truncate ${
                                isActive
                                  ? 'font-semibold text-[#1D4ED8] dark:text-[#93C5FD]'
                                  : 'font-medium text-[#0F172A] dark:text-[#E2E8F0]'
                              }`}
                            >
                              {item.title}
                            </span>
                            <div className="flex items-center gap-1.5 shrink-0">
                              {item.dirty && (
                                <span
                                  title="当前有未保存修改"
                                  className="w-2 h-2 rounded-full bg-amber-500 ring-2 ring-amber-200/70 dark:ring-amber-900/60"
                                />
                              )}
                              <span
                                className={`px-1.5 py-px rounded-md text-[10.5px] font-mono ${
                                  isActive
                                    ? 'bg-white/90 dark:bg-[#0D121D] text-[#1D4ED8] dark:text-[#93C5FD] font-semibold'
                                    : 'bg-[#F1F5F9] dark:bg-[#1E293B] text-[#64748B] dark:text-[#94A3B8]'
                                }`}
                              >
                                {item.statusLabel}
                              </span>
                            </div>
                          </div>
                          <div className="text-[11px] text-[#64748B] dark:text-[#94A3B8] truncate mt-0.5">
                            {item.subtitle}
                          </div>
                        </div>
                      </button>
                    );
                  })}
                </div>
              </div>
            ))}

            {filteredGroups.length === 0 && (
              <div className="py-8 px-3 text-center space-y-2">
                <div className="text-xs text-[#94A3B8]">
                  未找到匹配「{navSearch.trim()}」的设置项
                </div>
                <button
                  type="button"
                  onClick={() => setNavSearch('')}
                  className="text-xs font-medium text-[#2563EB] hover:underline"
                >
                  清空搜索词
                </button>
              </div>
            )}
          </nav>

          <div className="px-4 py-2.5 border-t border-[#F1F5F9] dark:border-[#1E293B] text-[11px] shrink-0">
            {dirtyCount > 0 ? (
              <span className="text-amber-600 dark:text-amber-400 font-medium inline-flex items-center gap-1.5">
                <span className="w-1.5 h-1.5 rounded-full bg-amber-500 shrink-0" />
                <span>当前有 {dirtyCount} 个模块存在未保存修改</span>
              </span>
            ) : (
              <span className="text-[#94A3B8]">共 6 项系统设置 · 支持横向扩展</span>
            )}
          </div>
        </aside>

        {/* 右侧单模块聚焦配置区 */}
        <main className="flex-1 overflow-y-auto px-6 py-6">
          <div className="max-w-4xl mx-auto">
            {activeSection === 'workspace_security' && (
              <WorkspaceSecuritySection
                companyName={companyName}
                onChangeCompanyName={setCompanyName}
                maskContact={maskContact}
                onChangeMaskContact={setMaskContact}
                dirty={workspaceSecurityDirty}
                saving={savingWorkspaceSecurity}
                onReset={resetWorkspaceSecurity}
                onSave={handleSaveWorkspaceSecurity}
              />
            )}

            {activeSection === 'translation_llm' && (
              <TranslationLlmSection
                translateMode={translateMode}
                onChangeTranslateMode={setTranslateMode}
                aiEnabled={aiEnabled}
                onChangeAiEnabled={setAiEnabled}
                aiBaseUrl={aiBaseUrl}
                onChangeAiBaseUrl={setAiBaseUrl}
                aiModel={aiModel}
                onChangeAiModel={setAiModel}
                aiKey={aiKey}
                onChangeAiKey={setAiKey}
                dirty={translationLlmDirty}
                saving={savingTranslationLlm}
                onReset={resetTranslationLlm}
                onSave={handleSaveTranslationLlm}
              />
            )}

            {activeSection === 'ai_autoreply' && (
              <AiAutoReplySection
                companyName={companyName}
                autoReplyEnabled={autoReplyEnabled}
                onChangeAutoReplyEnabled={setAutoReplyEnabled}
                autoEnableNewLeads={autoEnableNewLeads}
                onChangeAutoEnableNewLeads={setAutoEnableNewLeads}
                autoPauseOnHuman={autoPauseOnHuman}
                onChangeAutoPauseOnHuman={setAutoPauseOnHuman}
                debounceSeconds={debounceSeconds}
                onChangeDebounceSeconds={setDebounceSeconds}
                humanLikeReply={humanLikeReply}
                onChangeHumanLikeReply={setHumanLikeReply}
                maxReplyBubbles={maxReplyBubbles}
                onChangeMaxReplyBubbles={setMaxReplyBubbles}
                interBubbleDelayMs={interBubbleDelayMs}
                onChangeInterBubbleDelayMs={setInterBubbleDelayMs}
                companyPersona={companyPersona}
                onChangeCompanyPersona={setCompanyPersona}
                handoffRules={handoffRules}
                onChangeHandoffRules={setHandoffRules}
                knowledgeBase={knowledgeBase}
                onChangeKnowledgeBase={setKnowledgeBase}
                autoReplySystemPrompt={autoReplySystemPrompt}
                onChangeAutoReplySystemPrompt={setAutoReplySystemPrompt}
                defaultAutoReplyPrompt={defaultAutoReplyPrompt}
                dirty={aiAutoReplyDirty}
                saving={savingAiAutoReply}
                onReset={resetAiAutoReply}
                onSave={handleSaveAiAutoReply}
                onNavigateAiService={() => setActiveTab('ai_service')}
              />
            )}

            {activeSection === 'oss_storage' && (
              <OssStorageSection
                draft={ossDraft}
                onChangeField={handleChangeOssField}
                ossActive={ossActive}
                ossSource={ossSource}
                ossHasSecret={ossHasSecret}
                ossSecretPreview={ossSecretPreview}
                dirty={ossDirty}
                saving={savingOss}
                testing={testingOss}
                clearingSecret={clearingOssSecret}
                testResult={ossTestResult}
                onReset={resetOssDraft}
                onSave={handleSaveOSSConfig}
                onTest={handleTestOSSConfig}
                onClearSecret={handleClearOSSSecret}
              />
            )}

            {activeSection === 'sandbox_sim' && (
              <SandboxSimSection
                enableSandboxSim={enableSandboxSim}
                onChangeEnableSandboxSim={setEnableSandboxSim}
                simChannelCount={simChannelCount}
                dirty={sandboxSimDirty}
                saving={savingSandboxSim}
                purgingSim={purgingSim}
                onReset={resetSandboxSim}
                onSave={handleSaveSandboxSim}
                onPurgeSim={handlePurgeSimulation}
              />
            )}

            {activeSection === 'ai_audit_logs' && (
              <AiAuditLogsSection
                runs={aiRuns}
                loading={loadingRuns}
                profileFilter={logProfileFilter}
                onChangeProfileFilter={setLogProfileFilter}
                onRefresh={() => loadAIRuns(logProfileFilter)}
              />
            )}
          </div>
        </main>
      </div>
    </div>
  );
};
