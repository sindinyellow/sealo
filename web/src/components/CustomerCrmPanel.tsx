import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  AlertTriangle,
  ArrowLeft,
  ArrowRight,
  Download,
  FolderKanban,
  Mail,
  MessageSquare,
  Phone,
  RefreshCw,
  Search,
  UserCheck,
  UserPlus,
  Users,
  X,
} from 'lucide-react';
import {
  apiDownloadBlob,
  apiFetch,
  BatchCrmContactsPayload,
  buildMediaURL,
  ContactFollowUp,
  ContactIdentity,
  ContactItem,
  getStoredToken,
  QualStatus,
  TimelineMessage,
  User,
} from '../lib/api';
import { formatCountryNameZh } from '../lib/country';
import {
  getColorMeta,
  resolveStageMeta,
  resolveTagPillClass,
} from '../lib/dictionary';
import { useAppStore } from '../stores/appStore';
import { CRM_QUAL_META, CrmContactInspector, normalizeCrmQual } from './CrmContactInspector';
import { Avatar, Badge, SegmentedTabs, SelectField } from './ui/Primitives';
import { toast } from './ui/Toast';

type CrmViewMode = 'table' | 'kanban' | 'pool';
type PoolSubTab = 'unassigned' | 'sla' | 'no_private';
type KpiFilterKey = 'all' | 'valid' | 'pool' | 'no_private' | 'sla';
type ChannelFilterKey = 'all' | 'main_no_priv' | 'dual_track' | 'has_waba';

function isSlaTimeout(c: ContactItem): boolean {
  return c.last_msg_direction === 'in' && (c.unreplied_minutes || 0) >= 15;
}

function isMainNoPrivateAlert(c: ContactItem): boolean {
  return Boolean(c.has_shared_main) && !c.has_private_channel && normalizeCrmQual(c.qual_status) !== 'invalid';
}

export const CustomerCrmPanel: React.FC = () => {
  const {
    eventTick,
    enableSandboxSim,
    stageDict,
    tagDict,
    langDict,
    dictModalState,
    openDictModal,
    openContactInInbox,
    setActiveTab,
    markWhisperRead,
  } = useAppStore();

  const [contacts, setContacts] = useState<ContactItem[]>([]);
  const [teamUsers, setTeamUsers] = useState<User[]>([]);
  const [loading, setLoading] = useState(true);

  const [viewMode, setViewMode] = useState<CrmViewMode>('table');
  const [poolSubTab, setPoolSubTab] = useState<PoolSubTab>('unassigned');
  const [kpiFilter, setKpiFilter] = useState<KpiFilterKey>('all');

  // Multi-dimensional filters
  const [keyword, setKeyword] = useState('');
  const [ownerFilter, setOwnerFilter] = useState('all');
  const [stageFilter, setStageFilter] = useState('all');
  const [qualFilter, setQualFilter] = useState('all');
  const [tagFilter, setTagFilter] = useState('all');
  const [channelFilter, setChannelFilter] = useState<ChannelFilterKey>('all');

  // Batch selection state
  const [selectedIds, setSelectedIds] = useState<number[]>([]);
  const [batchOwnerId, setBatchOwnerId] = useState<string>('');
  const [batchStageKey, setBatchStageKey] = useState<string>('');
  const [batchQualStatus, setBatchQualStatus] = useState<QualStatus>('valid');
  const [batchTagLabel, setBatchTagLabel] = useState<string>('');
  const [batchBusy, setBatchBusy] = useState(false);

  // Kanban drag state
  const [draggingId, setDraggingId] = useState<number | null>(null);
  const [dragOverStage, setDragOverStage] = useState<string | null>(null);

  // Pool per-card seat selector
  const [poolPickMap, setPoolPickMap] = useState<Record<number, number>>({});
  const [poolBusyId, setPoolBusyId] = useState<number | null>(null);

  // 360° Customer Inspector state
  const [drawerContactId, setDrawerContactId] = useState<number | null>(null);
  const [drawerLoading, setDrawerLoading] = useState(false);
  const [drawerIdentities, setDrawerIdentities] = useState<ContactIdentity[]>([]);
  const [drawerFollowUps, setDrawerFollowUps] = useState<ContactFollowUp[]>([]);
  const [drawerMessages, setDrawerMessages] = useState<TimelineMessage[]>([]);
  const [drawerHasMain, setDrawerHasMain] = useState(false);
  const [drawerHasPriv, setDrawerHasPriv] = useState(false);
  const [drawerHasWaba, setDrawerHasWaba] = useState(false);
  const [lightboxUrl, setLightboxUrl] = useState<string | null>(null);

  const contactsRef = useRef<ContactItem[]>([]);
  contactsRef.current = contacts;
  const drawerContactIdRef = useRef<number | null>(null);
  drawerContactIdRef.current = drawerContactId;
  const timelineReqSeqRef = useRef(0);

  useEffect(() => {
    if (!lightboxUrl) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setLightboxUrl(null);
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [lightboxUrl]);

  // Create Contact Modal state
  const [createOpen, setCreateOpen] = useState(false);
  const [createName, setCreateName] = useState('');
  const [createPhone, setCreatePhone] = useState('');
  const [createEmail, setCreateEmail] = useState('');
  const [createCountry, setCreateCountry] = useState('');
  const [createOwnerId, setCreateOwnerId] = useState<string>('pool');
  const [createStage, setCreateStage] = useState<string>('');
  const [createQual, setCreateQual] = useState<QualStatus>('valid');
  const [createTags, setCreateTags] = useState<string[]>([]);
  const [createNotes, setCreateNotes] = useState('');
  const [createSubmitting, setCreateSubmitting] = useState(false);
  const [createConflictId, setCreateConflictId] = useState<number | null>(null);

  const loadCrmData = useCallback(async (manual = false) => {
    if (manual) setLoading(true);
    try {
      const [contactsRes, usersRes] = await Promise.all([
        apiFetch<{ contacts: ContactItem[] }>('/api/v1/contacts?scope=crm'),
        apiFetch<{ users: User[] }>('/api/v1/users'),
      ]);
      const list = contactsRes.contacts || [];
      const activeUsers = (usersRes.users || []).filter((u) => u.is_active);
      setContacts(list);
      setTeamUsers(activeUsers);
      setSelectedIds((prev) => prev.filter((id) => list.some((c) => c.id === id)));
      if (manual) toast.info('客户资产数据已同步');
    } catch (err: any) {
      if (manual) toast.error(err.message || '加载客户资产失败');
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    loadCrmData(false);
  }, [loadCrmData, eventTick, enableSandboxSim]);

  useEffect(() => {
    if (!batchOwnerId && teamUsers.length > 0) {
      setBatchOwnerId(String(teamUsers[0].id));
    }
  }, [teamUsers, batchOwnerId]);

  useEffect(() => {
    if (!batchStageKey && stageDict.length > 0) {
      setBatchStageKey(stageDict[0].key);
    }
    if (!createStage && stageDict.length > 0) {
      const def = stageDict.find((s) => s.is_default) || stageDict[0];
      setCreateStage(def.key);
    }
  }, [stageDict, batchStageKey, createStage]);

  useEffect(() => {
    if (!batchTagLabel && tagDict.length > 0) {
      setBatchTagLabel(tagDict[0].label);
    }
  }, [tagDict, batchTagLabel]);

  const stageCategoryMap = useMemo(() => {
    const map: Record<string, string> = {};
    for (const st of stageDict) {
      map[st.key] = st.category;
    }
    return map;
  }, [stageDict]);

  // KPI metrics
  const kpiStats = useMemo(() => {
    const total = contacts.length;
    const validActive = contacts.filter((c) => {
      const q = normalizeCrmQual(c.qual_status);
      return (q === 'key' || q === 'valid') && stageCategoryMap[c.stage] !== 'lost';
    }).length;
    const poolCount = contacts.filter((c) => !c.owner_user_id).length;
    const noPrivCount = contacts.filter(isMainNoPrivateAlert).length;
    const slaCount = contacts.filter(isSlaTimeout).length;
    const alertUnion = new Set<number>();
    contacts.forEach((c) => {
      if (!c.owner_user_id || isSlaTimeout(c) || isMainNoPrivateAlert(c)) {
        alertUnion.add(c.id);
      }
    });
    return {
      total,
      validActive,
      poolCount,
      noPrivCount,
      slaCount,
      alertUnionCount: alertUnion.size,
    };
  }, [contacts, stageCategoryMap]);

  // Filtered contact list
  const filteredContacts = useMemo(() => {
    const kw = keyword.trim().toLowerCase();
    return contacts.filter((c) => {
      const q = normalizeCrmQual(c.qual_status);
      if (kpiFilter === 'valid' && !((q === 'key' || q === 'valid') && stageCategoryMap[c.stage] !== 'lost')) {
        return false;
      }
      if (kpiFilter === 'pool' && c.owner_user_id) return false;
      if (kpiFilter === 'no_private' && !isMainNoPrivateAlert(c)) return false;
      if (kpiFilter === 'sla' && !isSlaTimeout(c)) return false;

      if (ownerFilter === 'pool' && c.owner_user_id) return false;
      if (ownerFilter !== 'all' && ownerFilter !== 'pool' && String(c.owner_user_id || '') !== ownerFilter) {
        return false;
      }
      if (stageFilter !== 'all' && c.stage !== stageFilter) return false;
      if (qualFilter !== 'all' && q !== qualFilter) return false;
      if (tagFilter !== 'all' && !(c.tags || []).includes(tagFilter)) return false;

      if (channelFilter === 'main_no_priv' && !isMainNoPrivateAlert(c)) return false;
      if (channelFilter === 'dual_track' && !(c.has_shared_main && c.has_private_channel)) return false;
      if (channelFilter === 'has_waba' && !c.has_waba_api) return false;

      if (kw) {
        const countryZh = formatCountryNameZh(c.country_code);
        const haystack = [
          c.display_name,
          c.primary_phone,
          c.email,
          c.country_code,
          countryZh,
          c.notes || '',
          (c.tags || []).join(' '),
        ]
          .join(' ')
          .toLowerCase();
        if (!haystack.includes(kw)) return false;
      }
      return true;
    });
  }, [
    contacts,
    kpiFilter,
    stageCategoryMap,
    ownerFilter,
    stageFilter,
    qualFilter,
    tagFilter,
    channelFilter,
    keyword,
  ]);

  const drawerContact = useMemo(
    () => contacts.find((c) => c.id === drawerContactId) || null,
    [contacts, drawerContactId]
  );

  const openContactDrawer = useCallback(
    async (contactId: number, opts?: { silent?: boolean }) => {
      const seq = ++timelineReqSeqRef.current;
      const isSwitching = drawerContactIdRef.current !== contactId;
      setDrawerContactId(contactId);

      if (isSwitching && !opts?.silent) {
        const local = contactsRef.current.find((c) => c.id === contactId);
        setDrawerHasMain(Boolean(local?.has_shared_main));
        setDrawerHasPriv(Boolean(local?.has_private_channel));
        setDrawerHasWaba(Boolean(local?.has_waba_api));
        setDrawerIdentities([]);
        setDrawerFollowUps([]);
        setDrawerMessages([]);
      }

      if (!opts?.silent) {
        setDrawerLoading(true);
      }
      try {
        const res = await apiFetch<{
          contact: ContactItem;
          has_shared_main: boolean;
          has_private_channel: boolean;
          has_waba_api?: boolean;
          identities: ContactIdentity[];
          follow_ups: ContactFollowUp[];
          messages?: TimelineMessage[];
        }>(`/api/v1/contacts/${contactId}/timeline?peek=1`);

        if (timelineReqSeqRef.current !== seq) return;

        setDrawerIdentities(res.identities || []);
        const list = res.follow_ups || [];
        setDrawerFollowUps(list);
        setDrawerMessages(res.messages || []);
        const maxWhisperId = list.reduce(
          (max, fu) => (fu.entry_type === 'whisper' && fu.id > max ? fu.id : max),
          0
        );
        if (maxWhisperId > 0) {
          markWhisperRead(contactId, maxWhisperId);
        }
        setDrawerHasMain(Boolean(res.has_shared_main));
        setDrawerHasPriv(Boolean(res.has_private_channel));
        setDrawerHasWaba(Boolean(res.has_waba_api));
      } catch (err: any) {
        if (timelineReqSeqRef.current === seq) {
          toast.error(err.message || '加载客户 360° 详情失败');
        }
      } finally {
        if (timelineReqSeqRef.current === seq && !opts?.silent) {
          setDrawerLoading(false);
        }
      }
    },
    [markWhisperRead]
  );

  const closeDrawer = useCallback(() => {
    timelineReqSeqRef.current += 1;
    setDrawerContactId(null);
    setDrawerLoading(false);
    setDrawerIdentities([]);
    setDrawerFollowUps([]);
    setDrawerMessages([]);
    setLightboxUrl(null);
  }, []);

  const handleKpiClick = (key: KpiFilterKey) => {
    const next = kpiFilter === key && key !== 'all' ? 'all' : key;
    setKpiFilter(next);
    if (next === 'pool') {
      setViewMode('pool');
      setPoolSubTab('unassigned');
    } else if (next === 'sla') {
      setViewMode('pool');
      setPoolSubTab('sla');
    } else if (next === 'no_private') {
      setViewMode('pool');
      setPoolSubTab('no_private');
    } else if (next === 'all' && viewMode === 'pool') {
      setViewMode('table');
    }
  };

  const handleSwitchView = (next: CrmViewMode) => {
    setViewMode(next);
    if (next !== 'pool' && (kpiFilter === 'pool' || kpiFilter === 'sla' || kpiFilter === 'no_private')) {
      setKpiFilter('all');
    }
  };

  const clearAllFilters = () => {
    setKpiFilter('all');
    setKeyword('');
    setOwnerFilter('all');
    setStageFilter('all');
    setQualFilter('all');
    setTagFilter('all');
    setChannelFilter('all');
    toast.info('已重置筛选条件');
  };

  // Inline / single-contact patch helper (optimistic scalar merge + conditional silent timeline sync)
  const patchContact = useCallback(
    async (
      contactId: number,
      payload: Record<string, any>,
      opts?: string | { successMsg?: string; silent?: boolean }
    ): Promise<boolean> => {
      const normalized =
        typeof opts === 'string' ? { successMsg: opts, silent: false } : opts || {};
      const prevSnapshot = contactsRef.current.find((c) => c.id === contactId);

      setContacts((prev) =>
        prev.map((c) => (c.id === contactId ? { ...c, ...payload } : c))
      );

      try {
        await apiFetch(`/api/v1/contacts/${contactId}`, {
          method: 'PATCH',
          body: JSON.stringify(payload),
        });
        await loadCrmData(false);

        const touchesAuditLog =
          Object.prototype.hasOwnProperty.call(payload, 'stage') ||
          Object.prototype.hasOwnProperty.call(payload, 'qual_status') ||
          Object.prototype.hasOwnProperty.call(payload, 'ai_takeover');

        if (drawerContactIdRef.current === contactId && touchesAuditLog) {
          await openContactDrawer(contactId, { silent: true });
        }
        if (normalized.successMsg && !normalized.silent) {
          toast.success(normalized.successMsg);
        }
        return true;
      } catch (err: any) {
        if (prevSnapshot) {
          setContacts((prev) =>
            prev.map((c) => (c.id === contactId ? prevSnapshot : c))
          );
        }
        toast.error(err.message || '更新客户档案失败');
        await loadCrmData(false);
        return false;
      }
    },
    [loadCrmData, openContactDrawer]
  );

  // Batch action runner
  const runBatchAction = async (payload: BatchCrmContactsPayload) => {
    if (selectedIds.length === 0) return;
    setBatchBusy(true);
    try {
      const res = await apiFetch<{ updated_count: number; message: string }>(
        '/api/v1/crm/contacts/batch',
        {
          method: 'POST',
          body: JSON.stringify(payload),
        }
      );
      toast.success(res.message || `已批量处理 ${res.updated_count} 位客户`);
      setSelectedIds([]);
      await loadCrmData(false);
      if (drawerContactIdRef.current && payload.contact_ids.includes(drawerContactIdRef.current)) {
        await openContactDrawer(drawerContactIdRef.current, { silent: true });
      }
    } catch (err: any) {
      toast.error(err.message || '批量操作失败');
    } finally {
      setBatchBusy(false);
    }
  };

  const handleExportCsv = async (onlySelected: boolean) => {
    try {
      const params = new URLSearchParams();
      if (onlySelected) {
        if (selectedIds.length === 0) {
          toast.error('请先勾选要导出的客户');
          return;
        }
        params.set('ids', selectedIds.join(','));
      } else {
        if (keyword.trim()) params.set('q', keyword.trim());
        if (ownerFilter !== 'all') params.set('owner', ownerFilter);
        if (stageFilter !== 'all') params.set('stage', stageFilter);
        if (qualFilter !== 'all') params.set('qual', qualFilter);
        if (tagFilter !== 'all') params.set('tag', tagFilter);
        if (channelFilter !== 'all') params.set('channel', channelFilter);
        if (kpiFilter !== 'all') params.set('kpi', kpiFilter);
      }
      const query = params.toString();
      const url = query ? `/api/v1/crm/contacts/export.csv?${query}` : '/api/v1/crm/contacts/export.csv';
      await apiDownloadBlob(
        url,
        `sealo_crm_contacts_${new Date().toISOString().slice(0, 10)}.csv`
      );
      toast.success(
        onlySelected
          ? `已导出选中的 ${selectedIds.length} 位客户 CSV`
          : `已导出当前筛选视图 (${filteredContacts.length} 位客户) CSV`
      );
    } catch (err: any) {
      toast.error(err.message || '导出 CSV 失败');
    }
  };

  const handleTransferOwner = useCallback(
    async (contactId: number, targetUserId: number | null) => {
      setPoolBusyId(contactId);
      try {
        if (targetUserId === null) {
          await apiFetch(`/api/v1/contacts/${contactId}/pool`, {
            method: 'POST',
            body: JSON.stringify({ action: 'release' }),
          });
          toast.success('客户已退回公海待分配池');
        } else {
          await apiFetch(`/api/v1/contacts/${contactId}/transfer`, {
            method: 'POST',
            body: JSON.stringify({ target_user_id: targetUserId }),
          });
          const target = teamUsers.find((u) => u.id === targetUserId);
          toast.success(`已指派给「${target?.display_name || '目标坐席'}」`);
        }
        await loadCrmData(false);
        if (drawerContactIdRef.current === contactId) {
          await openContactDrawer(contactId, { silent: true });
        }
      } catch (err: any) {
        toast.error(err.message || '调度归属失败');
      } finally {
        setPoolBusyId(null);
      }
    },
    [teamUsers, loadCrmData, openContactDrawer]
  );

  const handleMoveDrawerPool = useCallback(
    async (
      contactId: number,
      targetPool: 'pool_unassigned' | 'pool_key' | 'pool_valid' | 'pool_nurture' | 'pool_invalid'
    ) => {
      setPoolBusyId(contactId);
      try {
        const res = await apiFetch<{ message?: string }>(`/api/v1/contacts/${contactId}/pool`, {
          method: 'POST',
          body: JSON.stringify({ action: 'move', target_pool: targetPool }),
        });
        toast.success(res.message || '客户已移入指定流转池');
        await loadCrmData(false);
        if (drawerContactIdRef.current === contactId) {
          await openContactDrawer(contactId, { silent: true });
        }
      } catch (err: any) {
        toast.error(err.message || '移入流转池失败');
      } finally {
        setPoolBusyId(null);
      }
    },
    [loadCrmData, openContactDrawer]
  );

  const handleKanbanDrop = async (targetStageKey: string) => {
    setDragOverStage(null);
    if (!draggingId) return;
    const movingId = draggingId;
    setDraggingId(null);
    const current = contacts.find((c) => c.id === movingId);
    if (!current || current.stage === targetStageKey) return;

    const stMeta = resolveStageMeta(targetStageKey, stageDict);
    await patchContact(
      movingId,
      { stage: targetStageKey },
      `「${current.display_name}」已流转至「${stMeta.label}」`
    );
  };

  const handleStepStage = async (contact: ContactItem, delta: number) => {
    const idx = stageDict.findIndex((s) => s.key === contact.stage);
    const nextIdx = idx + delta;
    if (nextIdx < 0 || nextIdx >= stageDict.length) return;
    const targetStage = stageDict[nextIdx];
    await patchContact(
      contact.id,
      { stage: targetStage.key },
      `「${contact.display_name}」已调整至「${targetStage.label}」`
    );
  };

  const handleSubmitFollowUp = useCallback(
    async (
      contactId: number,
      content: string,
      entryType: 'manual' | 'whisper'
    ): Promise<boolean> => {
      try {
        const res = await apiFetch<{ follow_up?: ContactFollowUp }>(
          `/api/v1/contacts/${contactId}/followups`,
          {
            method: 'POST',
            body: JSON.stringify({ content, entry_type: entryType }),
          }
        );
        if (entryType === 'whisper' && res.follow_up?.id) {
          markWhisperRead(contactId, res.follow_up.id);
        }
        toast.success(
          entryType === 'whisper' ? '已写入内部批注并实时提醒负责人' : '已写入跟进小记'
        );
        await openContactDrawer(contactId, { silent: true });
        return true;
      } catch (err: any) {
        toast.error(err.message || '提交跟进小记失败');
        return false;
      }
    },
    [markWhisperRead, openContactDrawer]
  );

  // Create contact form submit
  const resetCreateForm = () => {
    setCreateName('');
    setCreatePhone('');
    setCreateEmail('');
    setCreateCountry('');
    setCreateOwnerId('pool');
    const def = stageDict.find((s) => s.is_default) || stageDict[0];
    setCreateStage(def?.key || 'following');
    setCreateQual('valid');
    setCreateTags([]);
    setCreateNotes('');
    setCreateConflictId(null);
  };

  const handleCreateSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!createPhone.trim()) {
      toast.error('请填写客户 WhatsApp 手机号');
      return;
    }
    setCreateSubmitting(true);
    setCreateConflictId(null);
    try {
      const token = getStoredToken();
      const headers: Record<string, string> = { 'Content-Type': 'application/json' };
      if (token) headers['Authorization'] = `Bearer ${token}`;

      const res = await fetch('/api/v1/crm/contacts', {
        method: 'POST',
        headers,
        body: JSON.stringify({
          display_name: createName.trim(),
          primary_phone: createPhone.trim(),
          email: createEmail.trim(),
          country_code: createCountry.trim().toUpperCase(),
          owner_user_id: createOwnerId === 'pool' ? null : Number(createOwnerId),
          stage: createStage,
          qual_status: createQual,
          tags: createTags,
          notes: createNotes.trim(),
        }),
      });
      const data = await res.json().catch(() => ({}));
      if (res.status === 409 && data.existing_contact_id) {
        setCreateConflictId(Number(data.existing_contact_id));
        toast.error(data.error || '该号码已存在客户档案');
        return;
      }
      if (!res.ok) {
        toast.error(data.error || `建档失败 (${res.status})`);
        return;
      }
      toast.success(
        data.upgraded_from_inbox
          ? `已关联收件箱既有会话并将「${data.contact?.display_name || createPhone}」升级为正式客户档案！`
          : `已预建档客户「${data.contact?.display_name || createPhone}」，后续进线将自动合流！`
      );
      setCreateOpen(false);
      resetCreateForm();
      await loadCrmData(false);
    } catch (err: any) {
      toast.error(err.message || '新建客户档案失败');
    } finally {
      setCreateSubmitting(false);
    }
  };

  const handleRemoveFromCrm = useCallback(
    async (contact: ContactItem) => {
      const ok = window.confirm(
        `确定将「${contact.display_name}」移出正式 CRM 客户档案库吗？\n\n注：移出后不会删除统一收件箱中的任何 WhatsApp 聊天记录，后续如需恢复可在收件箱重新点击「+ 建档入库」。`
      );
      if (!ok) return;
      setPoolBusyId(contact.id);
      try {
        await apiFetch(`/api/v1/contacts/${contact.id}/crm-archive`, {
          method: 'POST',
          body: JSON.stringify({ archived: false }),
        });
        toast.success(`已将「${contact.display_name}」移出档案库（收件箱聊天记录完整保留）`);
        closeDrawer();
        await loadCrmData(false);
      } catch (err: any) {
        toast.error(err.message || '移出档案库失败');
      } finally {
        setPoolBusyId(null);
      }
    },
    [closeDrawer, loadCrmData]
  );

  const renderChannelBadges = (c: ContactItem) => {
    return (
      <div className="flex flex-wrap items-center gap-1">
        {c.has_shared_main && (
          <span
            title="已通过团队公共主号联系"
            className="inline-flex items-center justify-center w-5 h-5 rounded-full bg-indigo-50 text-indigo-700 border border-indigo-200 dark:bg-indigo-950/60 dark:text-indigo-300 dark:border-indigo-700/70 text-[11px] font-bold"
          >
            主
          </span>
        )}
        {c.has_private_channel ? (
          <span
            title="已绑定销售个人私号"
            className="inline-flex items-center justify-center w-5 h-5 rounded-full bg-[#EFF6FF] text-[#1D4ED8] border border-[#BFDBFE] dark:bg-[#1E3A8A]/50 dark:text-[#93C5FD] dark:border-[#1E40AF] text-[11px] font-bold"
          >
            私
          </span>
        ) : (
          isMainNoPrivateAlert(c) && (
            <span
              title="仅公共主号进线，尚未引流添加个人私号"
              className="px-1.5 py-0.5 rounded border border-violet-200 bg-violet-50 text-violet-700 dark:border-violet-800/70 dark:bg-violet-950/50 dark:text-violet-300 text-[11px] font-medium whitespace-nowrap"
            >
              未引私
            </span>
          )
        )}
        {c.has_waba_api && (
          <span
            title="包含官方 Cloud API 通道"
            className="inline-flex items-center justify-center w-5 h-5 rounded-full bg-emerald-50 text-emerald-700 border border-emerald-200 dark:bg-emerald-950/60 dark:text-emerald-300 dark:border-emerald-700/70 text-[11px] font-bold"
          >
            W
          </span>
        )}
        {!c.has_shared_main &&
          !c.has_private_channel &&
          !c.has_waba_api && (
          <span className="px-1.5 py-0.5 rounded border border-[#E2E8F0] dark:border-[#2A3548] text-[#64748B] dark:text-[#94A3B8] text-[11px]">
            预建档
          </span>
        )}
      </div>
    );
  };

  // Pool inspection sub-lists
  const poolUnassignedList = useMemo(
    () => filteredContacts.filter((c) => !c.owner_user_id),
    [filteredContacts]
  );
  const poolSlaList = useMemo(
    () => filteredContacts.filter(isSlaTimeout),
    [filteredContacts]
  );
  const poolNoPrivateList = useMemo(
    () => filteredContacts.filter(isMainNoPrivateAlert),
    [filteredContacts]
  );

  const activePoolItems = useMemo(
    () =>
      poolSubTab === 'unassigned'
        ? poolUnassignedList
        : poolSubTab === 'sla'
        ? poolSlaList
        : poolNoPrivateList,
    [poolSubTab, poolUnassignedList, poolSlaList, poolNoPrivateList]
  );

  const inspectorNavList = useMemo(
    () => (viewMode === 'pool' ? activePoolItems : filteredContacts),
    [viewMode, activePoolItems, filteredContacts]
  );

  const inspectorIndex = useMemo(() => {
    if (!drawerContactId) return -1;
    return inspectorNavList.findIndex((c) => c.id === drawerContactId);
  }, [inspectorNavList, drawerContactId]);

  const handleNavigatePrev = useCallback(() => {
    if (inspectorIndex > 0) {
      void openContactDrawer(inspectorNavList[inspectorIndex - 1].id);
    }
  }, [inspectorIndex, inspectorNavList, openContactDrawer]);

  const handleNavigateNext = useCallback(() => {
    if (inspectorIndex >= 0 && inspectorIndex < inspectorNavList.length - 1) {
      void openContactDrawer(inspectorNavList[inspectorIndex + 1].id);
    }
  }, [inspectorIndex, inspectorNavList, openContactDrawer]);

  const allTableChecked =
    filteredContacts.length > 0 && filteredContacts.every((c) => selectedIds.includes(c.id));

  return (
    <div className="flex-1 flex flex-col h-full overflow-hidden bg-[#F8FAFC] dark:bg-[#0D121D]">
      {/* 顶栏 */}
      <div className="h-[60px] px-6 border-b border-[#E2E8F0] dark:border-[#222B3C] bg-white dark:bg-[#121826] flex items-center justify-between gap-4 shrink-0">
        <div className="flex items-center gap-3 min-w-0">
          <div className="w-8 h-8 rounded-lg bg-[#EFF6FF] dark:bg-[#1E3A8A]/40 text-[#2563EB] dark:text-[#60A5FA] flex items-center justify-center shrink-0">
            <FolderKanban className="w-4 h-4" />
          </div>
          <div className="min-w-0">
            <div className="flex items-center gap-2">
              <h1 className="text-[16px] font-semibold text-[#0F172A] dark:text-white truncate">
                客户资产 CRM
              </h1>
              <Badge variant="blue" className="hidden sm:inline-flex">
                管理员全局盘点
              </Badge>
            </div>
          </div>
        </div>

        <div className="flex items-center gap-2 shrink-0">
          <button
            type="button"
            onClick={() => loadCrmData(true)}
            className="ui-btn-secondary !h-[34px] px-3 text-xs"
          >
            <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />
            <span>刷新</span>
          </button>
          <button
            type="button"
            onClick={() => handleExportCsv(false)}
            className="ui-btn-secondary !h-[34px] px-3 text-xs"
          >
            <Download className="w-3.5 h-3.5" />
            <span>导出 CSV</span>
          </button>
          <button
            type="button"
            onClick={() => {
              resetCreateForm();
              setCreateOpen(true);
            }}
            className="ui-btn-primary !h-[34px] px-3.5 text-xs"
          >
            <UserPlus className="w-3.5 h-3.5" />
            <span>新建客户档案</span>
          </button>
        </div>
      </div>

      {/* 主体左右内联挤压分栏容器 */}
      <div className="flex-1 min-h-0 flex overflow-hidden relative">
        {/* 左栏：KPI + 筛选 + 画布 + 批量操作条 */}
        <div className="flex-1 min-w-0 flex flex-col min-h-0 overflow-hidden">
          {/* 顶部 5 张 KPI 点击快筛磁贴 */}
          <div
            className={`px-6 pt-4 pb-2.5 grid gap-3 shrink-0 ${
              drawerContact
                ? 'grid-cols-2 lg:grid-cols-3 2xl:grid-cols-5'
                : 'grid-cols-2 lg:grid-cols-5'
            }`}
          >
        {[
          {
            key: 'all' as KpiFilterKey,
            title: '全部客户资产',
            value: kpiStats.total,
            sub: '跨主私通道全量合流',
            accent: 'text-[#0F172A] dark:text-white',
            ring: 'border-[#2563EB] ring-2 ring-[#2563EB]/20',
          },
          {
            key: 'valid' as KpiFilterKey,
            title: '有效推进商机',
            value: kpiStats.validActive,
            sub: '定性有效且非归档',
            accent: 'text-emerald-600 dark:text-emerald-400',
            ring: 'border-emerald-500 ring-2 ring-emerald-500/20',
          },
          {
            key: 'pool' as KpiFilterKey,
            title: '待分配公海线索',
            value: kpiStats.poolCount,
            sub: '无负责人 · 点击即派单',
            accent: 'text-amber-600 dark:text-amber-400',
            ring: 'border-amber-500 ring-2 ring-amber-500/20',
          },
          {
            key: 'no_private' as KpiFilterKey,
            title: '主号未加私号预警',
            value: kpiStats.noPrivCount,
            sub: '防主号波动失联巡检',
            accent: 'text-violet-600 dark:text-violet-400',
            ring: 'border-violet-500 ring-2 ring-violet-500/20',
          },
          {
            key: 'sla' as KpiFilterKey,
            title: 'SLA 超时未回',
            value: kpiStats.slaCount,
            sub: '客户来信 ≥ 15 分钟未回',
            accent: 'text-rose-600 dark:text-rose-400',
            ring: 'border-rose-500 ring-2 ring-rose-500/20',
          },
        ].map((card) => {
          const active = kpiFilter === card.key;
          return (
            <button
              key={card.key}
              type="button"
              onClick={() => handleKpiClick(card.key)}
              className={`ui-card p-3.5 text-left transition-all hover:border-[#94A3B8] dark:hover:border-[#3B4963] ${
                active ? card.ring : ''
              }`}
            >
              <div className="flex items-center justify-between gap-2">
                <span className="text-xs font-medium text-[#64748B] dark:text-[#94A3B8]">
                  {card.title}
                </span>
                {active && (
                  <span className="text-[11px] font-semibold text-[#2563EB] dark:text-[#60A5FA]">
                    筛选中
                  </span>
                )}
              </div>
              <div className={`text-2xl font-bold font-mono mt-1 leading-none ${card.accent}`}>
                {card.value}
              </div>
              <div className="text-[11.5px] text-[#64748B] dark:text-[#94A3B8] mt-1.5 truncate">
                {card.sub}
              </div>
            </button>
          );
        })}
      </div>

      {/* 三视图切换 + 多维组合筛选栏 */}
      <div className="px-6 py-2.5 border-y border-[#E2E8F0] dark:border-[#222B3C] bg-white/80 dark:bg-[#121826]/80 space-y-2.5 shrink-0">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <SegmentedTabs<CrmViewMode>
            value={viewMode}
            onChange={handleSwitchView}
            options={[
              { value: 'table', label: '客户总表', count: filteredContacts.length },
              { value: 'kanban', label: '阶段漏斗看板' },
              {
                value: 'pool',
                label: '公海与异常巡检池',
                count: kpiStats.alertUnionCount,
              },
            ]}
          />
          <div className="text-xs text-[#64748B] dark:text-[#94A3B8]">
            命中 <span className="font-semibold text-[#0F172A] dark:text-white">{filteredContacts.length}</span> / 共 {contacts.length} 位客户资产
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <div className="relative flex-1 min-w-[220px] max-w-sm">
            <Search className="w-3.5 h-3.5 text-[#94A3B8] absolute left-3 top-1/2 -translate-y-1/2" />
            <input
              type="text"
              value={keyword}
              onChange={(e) => setKeyword(e.target.value)}
              placeholder="搜姓名 / 电话 / 邮箱 / 国家 / 标签 / 备注..."
              className="ui-input !h-8 !pl-8 !pr-3 !text-xs w-full"
            />
          </div>

          <div className="w-[140px]">
            <SelectField
              compact
              value={ownerFilter}
              onChange={(e) => setOwnerFilter(e.target.value)}
            >
              <option value="all">负责人：全部</option>
              <option value="pool">公海待分配</option>
              {teamUsers.map((u) => (
                <option key={u.id} value={String(u.id)}>
                  {u.display_name}
                </option>
              ))}
            </SelectField>
          </div>

          <div className="w-[148px]">
            <SelectField
              compact
              value={stageFilter}
              onChange={(e) => setStageFilter(e.target.value)}
            >
              <option value="all">阶段：全部漏斗</option>
              {stageDict.map((st) => (
                <option key={st.key} value={st.key}>
                  {st.label}
                </option>
              ))}
            </SelectField>
          </div>

          <div className="w-[120px]">
            <SelectField
              compact
              value={qualFilter}
              onChange={(e) => setQualFilter(e.target.value)}
            >
              <option value="all">分层：全部</option>
              <option value="key">重点</option>
              <option value="valid">有效</option>
              <option value="nurture">待培育</option>
              <option value="unprocessed">未定级</option>
              <option value="invalid">无效</option>
            </SelectField>
          </div>

          <div className="w-[138px]">
            <SelectField
              compact
              value={tagFilter}
              onChange={(e) => setTagFilter(e.target.value)}
            >
              <option value="all">标签：全部</option>
              {tagDict.map((tg) => (
                <option key={tg.label} value={tg.label}>
                  {tg.label}
                </option>
              ))}
            </SelectField>
          </div>

          <div className="w-[162px]">
            <SelectField
              compact
              value={channelFilter}
              onChange={(e) => setChannelFilter(e.target.value as ChannelFilterKey)}
            >
              <option value="all">双轨通道：全部</option>
              <option value="main_no_priv">仅主号未加私号</option>
              <option value="dual_track">主私双轨已沉淀</option>
              <option value="has_waba">含 Cloud API (W)</option>
            </SelectField>
          </div>

          <button
            type="button"
            onClick={clearAllFilters}
            className="h-8 px-2.5 rounded-lg text-xs text-[#64748B] hover:text-[#0F172A] dark:hover:text-white hover:bg-[#F1F5F9] dark:hover:bg-[#1E293B] transition-colors"
          >
            清空筛选
          </button>
        </div>
      </div>

      {/* 主画布区 */}
      <div className="flex-1 min-h-0 overflow-auto p-6">
        {/* 视图 1：全量客户总表 */}
        {viewMode === 'table' && (
          <div className="ui-card overflow-hidden">
            {filteredContacts.length === 0 ? (
              <div className="py-16 px-6 text-center space-y-3">
                <Users className="w-9 h-9 text-[#94A3B8] mx-auto" />
                <div className="text-sm font-semibold text-[#0F172A] dark:text-white">
                  {contacts.length === 0 ? '暂无正式建档客户资产' : '暂无符合筛选条件的客户档案'}
                </div>
                <p className="text-xs text-[#64748B] dark:text-[#94A3B8] max-w-md mx-auto leading-relaxed">
                  {contacts.length === 0
                    ? 'WhatsApp 新进线默认仅展示在「统一收件箱」中，不会自动建档污染客户库。您可在收件箱点击「+ 建档入库」，或点击右上角手动预建档。'
                    : '可点击「清空筛选」查看全库，或点击右上角「新建客户档案」手动预建档'}
                </p>
                {contacts.length === 0 && (
                  <div className="flex items-center justify-center gap-2 pt-1">
                    <button
                      type="button"
                      onClick={() => setActiveTab('inbox')}
                      className="ui-btn-secondary !h-[34px] !px-3.5 !text-xs"
                    >
                      <MessageSquare className="w-3.5 h-3.5" />
                      <span>去统一收件箱筛选建档</span>
                    </button>
                    <button
                      type="button"
                      onClick={() => {
                        resetCreateForm();
                        setCreateOpen(true);
                      }}
                      className="ui-btn-primary !h-[34px] !px-3.5 !text-xs"
                    >
                      <UserPlus className="w-3.5 h-3.5" />
                      <span>手动新建客户档案</span>
                    </button>
                  </div>
                )}
              </div>
            ) : (
              <div className="overflow-x-auto">
                <table className="w-full text-left border-collapse">
                  <thead>
                    <tr className="border-b border-[#E2E8F0] dark:border-[#222B3C] bg-[#F8FAFC] dark:bg-[#0D121D] text-xs font-semibold text-[#64748B] dark:text-[#94A3B8]">
                      <th className="p-3 w-10">
                        <input
                          type="checkbox"
                          checked={allTableChecked}
                          onChange={(e) =>
                            setSelectedIds(
                              e.target.checked ? filteredContacts.map((c) => c.id) : []
                            )
                          }
                          className="rounded border-[#CBD5E1] cursor-pointer"
                        />
                      </th>
                      <th className="p-3 min-w-[210px]">客户档案 / 联系方式</th>
                      <th className="p-3 min-w-[110px]">双轨通道</th>
                      <th className="p-3 min-w-[115px]">归属负责人</th>
                      <th className="p-3 min-w-[148px]">漏斗阶段</th>
                      <th className="p-3 min-w-[104px]">线索定性</th>
                      <th className="p-3 min-w-[180px]">业务标签</th>
                      <th className="p-3 min-w-[190px]">最近动态 / SLA</th>
                      <th className="p-3 text-right min-w-[155px]">操作</th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-[#E2E8F0]/80 dark:divide-[#222B3C] text-xs">
                    {filteredContacts.map((c) => {
                      const checked = selectedIds.includes(c.id);
                      const isActive = drawerContactId === c.id;
                      const qual = normalizeCrmQual(c.qual_status);
                      const qualMeta = CRM_QUAL_META[qual] || CRM_QUAL_META.unprocessed;
                      const stMeta = resolveStageMeta(c.stage, stageDict);
                      const stColor = getColorMeta(stMeta.color);
                      const timeout = isSlaTimeout(c);

                      return (
                        <tr
                          key={c.id}
                          onClick={() => openContactDrawer(c.id)}
                          className={`cursor-pointer transition-colors ${
                            isActive
                              ? 'bg-[#EFF6FF] dark:bg-[#1E3A8A]/30'
                              : checked
                              ? 'bg-[#EFF6FF]/50 dark:bg-[#1E3A8A]/15 hover:bg-[#EFF6FF]/75 dark:hover:bg-[#1E3A8A]/25'
                              : 'hover:bg-[#F8FAFC] dark:hover:bg-[#161F30]'
                          }`}
                        >
                          <td
                            onClick={(e) => e.stopPropagation()}
                            className={`p-3 align-top ${
                              isActive ? 'shadow-[inset_3px_0_0_#2563EB]' : ''
                            }`}
                          >
                            <input
                              type="checkbox"
                              checked={checked}
                              onChange={(e) => {
                                if (e.target.checked) {
                                  setSelectedIds((prev) =>
                                    prev.includes(c.id) ? prev : [...prev, c.id]
                                  );
                                } else {
                                  setSelectedIds((prev) => prev.filter((id) => id !== c.id));
                                }
                              }}
                              className="rounded border-[#CBD5E1] cursor-pointer mt-1.5"
                            />
                          </td>

                          <td className="p-3 align-top">
                            <div className="flex items-start gap-2.5">
                              <Avatar name={c.display_name} src={buildMediaURL(c.avatar_url)} size="sm" />
                              <div className="min-w-0">
                                <div className="text-[13px] font-semibold text-[#0F172A] dark:text-white hover:text-[#2563EB] truncate max-w-[170px]">
                                  {c.display_name}
                                </div>
                                <div className="text-xs text-[#64748B] dark:text-[#94A3B8] mt-0.5 font-mono truncate">
                                  {c.primary_phone || '未登记号码'}
                                  {c.country_code ? ` · ${formatCountryNameZh(c.country_code)}` : ''}
                                </div>
                                {c.email && (
                                  <div className="text-[11.5px] text-[#64748B] dark:text-[#94A3B8] truncate max-w-[180px]">
                                    {c.email}
                                  </div>
                                )}
                              </div>
                            </div>
                          </td>

                          <td className="p-3 align-top">{renderChannelBadges(c)}</td>

                          <td className="p-3 align-top">
                            {c.owner_user_id ? (
                              <Badge variant="neutral">
                                {c.owner_name || `坐席 #${c.owner_user_id}`}
                              </Badge>
                            ) : (
                              <Badge variant="amber">公海待分配</Badge>
                            )}
                          </td>

                          <td onClick={(e) => e.stopPropagation()} className="p-3 align-top">
                            <select
                              value={c.stage}
                              onChange={(e) => patchContact(c.id, { stage: e.target.value })}
                              className={`h-7 px-2 rounded-md border text-xs font-medium cursor-pointer ${stColor.pillClass}`}
                            >
                              {stageDict.map((opt) => (
                                <option key={opt.key} value={opt.key}>
                                  {opt.label}
                                </option>
                              ))}
                            </select>
                          </td>

                          <td onClick={(e) => e.stopPropagation()} className="p-3 align-top">
                            <select
                              value={qual}
                              onChange={(e) =>
                                patchContact(c.id, { qual_status: e.target.value as QualStatus })
                              }
                              className={`h-7 px-2 rounded-md border text-xs font-medium cursor-pointer ${qualMeta.badgeClass}`}
                            >
                              <option value="key">重点</option>
                              <option value="valid">有效</option>
                              <option value="nurture">待培育</option>
                              <option value="unprocessed">未定级</option>
                              <option value="invalid">无效</option>
                            </select>
                          </td>

                          <td className="p-3 align-top">
                            {(c.tags || []).length > 0 ? (
                              <div className="flex flex-wrap gap-1">
                                {(c.tags || []).slice(0, 3).map((t) => (
                                  <span
                                    key={t}
                                    className={`px-1.5 py-0.5 rounded border text-[11px] font-medium ${resolveTagPillClass(
                                      t,
                                      tagDict
                                    )}`}
                                  >
                                    {t}
                                  </span>
                                ))}
                                {(c.tags || []).length > 3 && (
                                  <span className="text-[11px] text-[#64748B]">
                                    +{(c.tags || []).length - 3}
                                  </span>
                                )}
                              </div>
                            ) : (
                              <span className="text-xs text-[#94A3B8]">--</span>
                            )}
                          </td>

                          <td className="p-3 align-top">
                            <div className="flex items-center gap-1.5 mb-1">
                              <span className="text-[11.5px] text-[#64748B] font-mono">
                                {c.last_msg_at || '暂无会话'}
                              </span>
                              {timeout && (
                                <Badge variant="rose">超时 {c.unreplied_minutes}m</Badge>
                              )}
                            </div>
                            <div className="text-xs text-[#64748B] dark:text-[#94A3B8] line-clamp-2 max-w-[205px]">
                              {c.last_msg_preview || c.notes || '点击查看完整档案与会话快照'}
                            </div>
                          </td>

                          <td
                            onClick={(e) => e.stopPropagation()}
                            className="p-3 align-top text-right whitespace-nowrap"
                          >
                            <div className="inline-flex items-center gap-1.5">
                              <button
                                type="button"
                                onClick={() => openContactDrawer(c.id)}
                                className={`!h-7 !px-2.5 !text-xs ${
                                  isActive
                                    ? 'ui-btn-secondary !border-[#2563EB] !text-[#2563EB] dark:!text-[#60A5FA]'
                                    : 'ui-btn-secondary'
                                }`}
                              >
                                {isActive ? '巡检中' : '360° 详情'}
                              </button>
                              <button
                                type="button"
                                onClick={() => openContactInInbox(c.id)}
                                className="ui-btn-primary !h-7 !px-2.5 !text-xs"
                              >
                                去聊天
                              </button>
                            </div>
                          </td>
                        </tr>
                      );
                    })}
                  </tbody>
                </table>
              </div>
            )}
          </div>
        )}

        {/* 视图 2：阶段漏斗看板 */}
        {viewMode === 'kanban' && (
          <div className="flex gap-3.5 h-full min-h-[460px] overflow-x-auto pb-2">
            {stageDict.map((st, idx) => {
              const colItems = filteredContacts.filter((c) => c.stage === st.key);
              const colorMeta = getColorMeta(st.color);
              const isDropTarget = dragOverStage === st.key;
              return (
                <div
                  key={st.key}
                  onDragOver={(e) => {
                    e.preventDefault();
                    if (dragOverStage !== st.key) setDragOverStage(st.key);
                  }}
                  onDragLeave={() => {
                    if (dragOverStage === st.key) setDragOverStage(null);
                  }}
                  onDrop={(e) => {
                    e.preventDefault();
                    handleKanbanDrop(st.key);
                  }}
                  className={`w-[292px] shrink-0 ui-card flex flex-col max-h-full transition-all ${
                    isDropTarget ? 'ring-2 ring-[#2563EB] bg-[#EFF6FF]/40 dark:bg-[#1E3A8A]/20' : ''
                  }`}
                >
                  <div className="px-3.5 py-3 border-b border-[#E2E8F0] dark:border-[#222B3C] flex items-center justify-between shrink-0">
                    <div className="flex items-center gap-2 min-w-0">
                      <span className={`w-2.5 h-2.5 rounded-full shrink-0 ${colorMeta.dotClass}`} />
                      <span className="text-[13px] font-semibold text-[#0F172A] dark:text-white truncate">
                        {st.label}
                      </span>
                    </div>
                    <Badge variant="neutral">{colItems.length}</Badge>
                  </div>

                  <div className="p-2.5 space-y-2.5 overflow-y-auto flex-1">
                    {colItems.length === 0 ? (
                      <div className="py-10 px-4 text-center text-xs text-[#94A3B8] border border-dashed border-[#CBD5E1] dark:border-[#2A3548] rounded-xl">
                        拖拽客户卡片至此阶段
                      </div>
                    ) : (
                      colItems.map((c) => {
                        const qual = normalizeCrmQual(c.qual_status);
                        const qualMeta = CRM_QUAL_META[qual] || CRM_QUAL_META.unprocessed;
                        const timeout = isSlaTimeout(c);
                        const isActive = drawerContactId === c.id;
                        return (
                          <div
                            key={c.id}
                            draggable
                            onDragStart={() => setDraggingId(c.id)}
                            onDragEnd={() => {
                              setDraggingId(null);
                              setDragOverStage(null);
                            }}
                            className={`p-3 rounded-xl border bg-[#F8FAFC] dark:bg-[#0D121D] hover:border-[#2563EB]/60 cursor-grab active:cursor-grabbing space-y-2 transition-colors ${
                              isActive
                                ? 'border-[#2563EB] ring-2 ring-[#2563EB]/25 bg-[#EFF6FF]/40 dark:bg-[#1E3A8A]/20'
                                : 'border-[#E2E8F0] dark:border-[#222B3C]'
                            } ${draggingId === c.id ? 'opacity-50 scale-[0.98]' : ''}`}
                          >
                            <div className="flex items-start justify-between gap-2">
                              <div
                                className="flex items-start gap-2.5 min-w-0 cursor-pointer"
                                onClick={() => openContactDrawer(c.id)}
                              >
                                <Avatar
                                  name={c.display_name}
                                  src={buildMediaURL(c.avatar_url)}
                                  size="sm"
                                />
                                <div className="min-w-0">
                                  <div className="text-[13px] font-semibold text-[#0F172A] dark:text-white hover:text-[#2563EB] truncate">
                                    {c.display_name}
                                  </div>
                                  <div className="text-[11.5px] text-[#64748B] dark:text-[#94A3B8] font-mono truncate">
                                    {c.country_code ? `${formatCountryNameZh(c.country_code)} · ` : ''}
                                    {c.primary_phone || '未登记'}
                                  </div>
                                </div>
                              </div>
                              <span
                                className={`px-1.5 py-0.5 rounded border text-[11px] font-medium shrink-0 ${qualMeta.badgeClass}`}
                              >
                                {qualMeta.label}
                              </span>
                            </div>

                            <div className="flex flex-wrap items-center gap-1">
                              {renderChannelBadges(c)}
                              {timeout && (
                                <Badge variant="rose">超时 {c.unreplied_minutes}m</Badge>
                              )}
                            </div>

                            {(c.tags || []).length > 0 && (
                              <div className="flex flex-wrap gap-1">
                                {(c.tags || []).slice(0, 3).map((t) => (
                                  <span
                                    key={t}
                                    className={`px-1.5 py-0.5 rounded border text-[11px] font-medium ${resolveTagPillClass(
                                      t,
                                      tagDict
                                    )}`}
                                  >
                                    {t}
                                  </span>
                                ))}
                                {(c.tags || []).length > 3 && (
                                  <span className="text-[11px] text-[#64748B]">
                                    +{(c.tags || []).length - 3}
                                  </span>
                                )}
                              </div>
                            )}

                            {c.notes?.trim() && (
                              <div className="p-2 rounded-lg bg-white dark:bg-[#121826] border border-[#E2E8F0] dark:border-[#222B3C] text-[11.5px] text-[#64748B] dark:text-[#94A3B8] line-clamp-2">
                                {c.notes}
                              </div>
                            )}

                            <div className="pt-2 border-t border-[#E2E8F0] dark:border-[#222B3C] flex items-center justify-between gap-2 text-xs">
                              <span
                                className={
                                  c.owner_user_id
                                    ? 'text-[#64748B] dark:text-[#94A3B8] truncate'
                                    : 'text-amber-600 dark:text-amber-400 font-semibold truncate'
                                }
                              >
                                {c.owner_user_id ? c.owner_name || `坐席 #${c.owner_user_id}` : '公海待分配'}
                              </span>
                              <div className="flex items-center gap-1 shrink-0">
                                {idx > 0 && (
                                  <button
                                    type="button"
                                    title="移至上一阶段"
                                    onClick={() => handleStepStage(c, -1)}
                                    className="p-1 rounded border border-[#CBD5E1] dark:border-[#2A3548] hover:bg-white dark:hover:bg-[#1E293B]"
                                  >
                                    <ArrowLeft className="w-3 h-3" />
                                  </button>
                                )}
                                {idx < stageDict.length - 1 && (
                                  <button
                                    type="button"
                                    title="推进至下一阶段"
                                    onClick={() => handleStepStage(c, 1)}
                                    className="p-1 rounded border border-[#CBD5E1] dark:border-[#2A3548] hover:bg-white dark:hover:bg-[#1E293B]"
                                  >
                                    <ArrowRight className="w-3 h-3" />
                                  </button>
                                )}
                                <button
                                  type="button"
                                  onClick={() => openContactDrawer(c.id)}
                                  className="px-2 py-0.5 rounded bg-[#EFF6FF] dark:bg-[#1E3A8A]/40 text-[#2563EB] dark:text-[#93C5FD] text-xs font-medium"
                                >
                                  详情
                                </button>
                              </div>
                            </div>
                          </div>
                        );
                      })
                    )}
                  </div>
                </div>
              );
            })}
          </div>
        )}

        {/* 视图 3：公海与异常巡检池 */}
        {viewMode === 'pool' && (
          <div className="space-y-4">
            <div className="flex flex-wrap items-center justify-between gap-3">
              <SegmentedTabs<PoolSubTab>
                size="sm"
                value={poolSubTab}
                onChange={setPoolSubTab}
                options={[
                  {
                    value: 'unassigned',
                    label: '待分配公海池',
                    count: poolUnassignedList.length,
                  },
                  {
                    value: 'sla',
                    label: 'SLA 超时未回督办',
                    count: poolSlaList.length,
                  },
                  {
                    value: 'no_private',
                    label: '主号未引流私号预警',
                    count: poolNoPrivateList.length,
                  },
                ]}
              />
              <div className="text-xs text-[#64748B] dark:text-[#94A3B8]">
                {poolSubTab === 'unassigned' &&
                  '集中处理无负责人新线索，可直接选定业务坐席一键派单'}
                {poolSubTab === 'sla' &&
                  '客户发送最新消息超 15 分钟未响应，管理员可直接转派兜底或进入收件箱督办'}
                {poolSubTab === 'no_private' &&
                  '仅在公共主号联系、尚未引导绑定个人私号 (私) 的有效客户，防止主号异常失联'}
              </div>
            </div>

            {activePoolItems.length === 0 ? (
              <div className="ui-card py-16 text-center space-y-2">
                <UserCheck className="w-9 h-9 text-emerald-500 mx-auto" />
                <div className="text-sm font-semibold text-[#0F172A] dark:text-white">
                  当前巡检项已清零
                </div>
                <p className="text-xs text-[#64748B] dark:text-[#94A3B8]">
                  该巡检分类下暂无待处理客户资产
                </p>
              </div>
            ) : (
              <div
                className={`grid gap-4 ${
                  drawerContact
                    ? 'grid-cols-1 md:grid-cols-2 2xl:grid-cols-3'
                    : 'grid-cols-1 md:grid-cols-2 xl:grid-cols-3'
                }`}
              >
                {activePoolItems.map((c) => {
                  const stMeta = resolveStageMeta(c.stage, stageDict);
                  const stColor = getColorMeta(stMeta.color);
                  const selectedSeat =
                    poolPickMap[c.id] ?? c.owner_user_id ?? teamUsers[0]?.id ?? 0;
                  const isActive = drawerContactId === c.id;

                  return (
                    <div
                      key={c.id}
                      className={`ui-card p-4 flex flex-col justify-between gap-3.5 ${
                        isActive ? '!border-[#2563EB] ring-2 ring-[#2563EB]/25' : ''
                      }`}
                    >
                      <div className="space-y-2.5">
                        <div className="flex items-start justify-between gap-2">
                          <div
                            className="flex items-start gap-2.5 min-w-0 cursor-pointer"
                            onClick={() => openContactDrawer(c.id)}
                          >
                            <Avatar
                              name={c.display_name}
                              src={buildMediaURL(c.avatar_url)}
                              size="sm"
                            />
                            <div className="min-w-0">
                              <div className="text-[14px] font-semibold text-[#0F172A] dark:text-white hover:text-[#2563EB] truncate">
                                {c.display_name}
                              </div>
                              <div className="text-xs text-[#64748B] dark:text-[#94A3B8] font-mono mt-0.5">
                                {c.primary_phone || '未登记'}
                                {c.country_code ? ` · ${formatCountryNameZh(c.country_code)}` : ''}
                              </div>
                            </div>
                          </div>
                          <span
                            className={`px-2 py-0.5 rounded-md border text-xs font-medium shrink-0 ${stColor.pillClass}`}
                          >
                            {stMeta.label}
                          </span>
                        </div>

                        <div className="flex flex-wrap items-center gap-1.5">
                          {renderChannelBadges(c)}
                          {isSlaTimeout(c) && (
                            <Badge variant="rose">超时 {c.unreplied_minutes} 分钟未回</Badge>
                          )}
                          {c.owner_user_id ? (
                            <Badge variant="neutral">
                              当前：{c.owner_name || `坐席 #${c.owner_user_id}`}
                            </Badge>
                          ) : (
                            <Badge variant="amber">公海未认领</Badge>
                          )}
                        </div>

                        <div className="p-2.5 rounded-lg bg-[#F8FAFC] dark:bg-[#0D121D] border border-[#E2E8F0] dark:border-[#222B3C] text-xs space-y-1">
                          <div className="flex items-center justify-between text-[11.5px] text-[#64748B]">
                            <span>最新动态</span>
                            <span className="font-mono">{c.last_msg_at || '暂无消息'}</span>
                          </div>
                          <div className="text-[#334155] dark:text-[#CBD5E1] line-clamp-2">
                            {c.last_msg_preview || c.notes || '暂无对话摘要'}
                          </div>
                        </div>
                      </div>

                      <div className="pt-2.5 border-t border-[#E2E8F0] dark:border-[#222B3C] space-y-2.5">
                        <div className="flex items-center gap-2">
                          <div className="flex-1">
                            <SelectField
                              compact
                              value={String(selectedSeat)}
                              onChange={(e) =>
                                setPoolPickMap((prev) => ({
                                  ...prev,
                                  [c.id]: Number(e.target.value),
                                }))
                              }
                            >
                              {teamUsers.map((u) => (
                                <option key={u.id} value={u.id}>
                                  {u.display_name} ({u.role === 'admin' ? '管理员' : '坐席'})
                                </option>
                              ))}
                            </SelectField>
                          </div>
                          <button
                            type="button"
                            disabled={!selectedSeat || poolBusyId === c.id}
                            onClick={() => handleTransferOwner(c.id, selectedSeat)}
                            className="ui-btn-primary !h-8 !px-3 !text-xs shrink-0"
                          >
                            {poolBusyId === c.id
                              ? '处理中...'
                              : c.owner_user_id
                              ? '立即转派'
                              : '一键派单'}
                          </button>
                        </div>

                        <div className="flex items-center justify-between text-xs">
                          <button
                            type="button"
                            onClick={() => openContactDrawer(c.id)}
                            className="text-[#64748B] hover:text-[#0F172A] dark:hover:text-white font-medium"
                          >
                            查看 360° 档案 →
                          </button>
                          <button
                            type="button"
                            onClick={() => openContactInInbox(c.id)}
                            className="inline-flex items-center gap-1 text-[#2563EB] dark:text-[#60A5FA] font-semibold hover:underline"
                          >
                            <MessageSquare className="w-3.5 h-3.5" />
                            <span>去收件箱回复</span>
                          </button>
                        </div>
                      </div>
                    </div>
                  );
                })}
              </div>
            )}
          </div>
        )}
      </div>

      {/* 底部悬浮批量治理工具栏 */}
      {selectedIds.length > 0 && viewMode === 'table' && (
        <div className="shrink-0 px-6 py-3 border-t border-[#E2E8F0] dark:border-[#222B3C] bg-white dark:bg-[#121826] shadow-[0_-4px_16px_rgba(15,23,42,0.06)] flex flex-wrap items-center justify-between gap-3">
          <div className="flex items-center gap-2.5 text-xs">
            <Badge variant="blue">已选 {selectedIds.length} 位客户</Badge>
            <span className="text-[#64748B] dark:text-[#94A3B8]">
              所有批量变更将同步写入系统跟进审计日志
            </span>
          </div>

          <div className="flex flex-wrap items-center gap-2">
            {/* 指派负责人 */}
            <div className="flex items-center gap-1.5">
              <div className="w-[120px]">
                <SelectField
                  compact
                  value={batchOwnerId}
                  onChange={(e) => setBatchOwnerId(e.target.value)}
                >
                  {teamUsers.map((u) => (
                    <option key={u.id} value={String(u.id)}>
                      {u.display_name}
                    </option>
                  ))}
                </SelectField>
              </div>
              <button
                type="button"
                disabled={batchBusy || !batchOwnerId}
                onClick={() =>
                  runBatchAction({
                    contact_ids: selectedIds,
                    action: 'assign',
                    target_user_id: Number(batchOwnerId),
                  })
                }
                className="ui-btn-secondary !h-8 !px-2.5 !text-xs"
              >
                指派
              </button>
            </div>

            {/* 批量改阶段 */}
            <div className="flex items-center gap-1.5">
              <div className="w-[130px]">
                <SelectField
                  compact
                  value={batchStageKey}
                  onChange={(e) => setBatchStageKey(e.target.value)}
                >
                  {stageDict.map((st) => (
                    <option key={st.key} value={st.key}>
                      {st.label}
                    </option>
                  ))}
                </SelectField>
              </div>
              <button
                type="button"
                disabled={batchBusy || !batchStageKey}
                onClick={() =>
                  runBatchAction({
                    contact_ids: selectedIds,
                    action: 'update_stage',
                    stage: batchStageKey,
                  })
                }
                className="ui-btn-secondary !h-8 !px-2.5 !text-xs"
              >
                改阶段
              </button>
            </div>

            {/* 批量改定性 */}
            <div className="flex items-center gap-1.5">
              <div className="w-[92px]">
                <SelectField
                  compact
                  value={batchQualStatus}
                  onChange={(e) => setBatchQualStatus(e.target.value as QualStatus)}
                >
                  <option value="key">重点</option>
                  <option value="valid">有效</option>
                  <option value="nurture">待培育</option>
                  <option value="unprocessed">未定级</option>
                  <option value="invalid">无效</option>
                </SelectField>
              </div>
              <button
                type="button"
                disabled={batchBusy}
                onClick={() =>
                  runBatchAction({
                    contact_ids: selectedIds,
                    action: 'update_qual',
                    qual_status: batchQualStatus,
                  })
                }
                className="ui-btn-secondary !h-8 !px-2.5 !text-xs"
              >
                改定性
              </button>
            </div>

            {/* 批量增删标签 */}
            {tagDict.length > 0 && (
              <div className="flex items-center gap-1.5">
                <div className="w-[116px]">
                  <SelectField
                    compact
                    value={batchTagLabel}
                    onChange={(e) => setBatchTagLabel(e.target.value)}
                  >
                    {tagDict.map((tg) => (
                      <option key={tg.label} value={tg.label}>
                        {tg.label}
                      </option>
                    ))}
                  </SelectField>
                </div>
                <button
                  type="button"
                  disabled={batchBusy || !batchTagLabel}
                  onClick={() =>
                    runBatchAction({
                      contact_ids: selectedIds,
                      action: 'add_tags',
                      tags: [batchTagLabel],
                    })
                  }
                  className="ui-btn-secondary !h-8 !px-2.5 !text-xs"
                >
                  + 贴标
                </button>
                <button
                  type="button"
                  disabled={batchBusy || !batchTagLabel}
                  onClick={() =>
                    runBatchAction({
                      contact_ids: selectedIds,
                      action: 'remove_tags',
                      tags: [batchTagLabel],
                    })
                  }
                  className="ui-btn-secondary !h-8 !px-2.5 !text-xs"
                >
                  移除标
                </button>
              </div>
            )}

            <button
              type="button"
              disabled={batchBusy}
              onClick={() =>
                runBatchAction({
                  contact_ids: selectedIds,
                  action: 'release_pool',
                })
              }
              className="h-8 px-2.5 rounded-lg border border-amber-300 bg-amber-50 text-amber-700 hover:bg-amber-100 dark:border-amber-800 dark:bg-amber-950/40 dark:text-amber-300 text-xs font-medium"
            >
              退回公海
            </button>

            <button
              type="button"
              disabled={batchBusy}
              onClick={() => {
                const ok = window.confirm(
                  `确定将选中的 ${selectedIds.length} 条记录移出正式 CRM 客户档案库吗？\n\n移出后仍可在「统一收件箱」保留并查看完整聊天记录。`
                );
                if (!ok) return;
                runBatchAction({
                  contact_ids: selectedIds,
                  action: 'remove_crm',
                });
              }}
              className="h-8 px-2.5 rounded-lg border border-rose-300 bg-rose-50 text-rose-700 hover:bg-rose-100 dark:border-rose-800 dark:bg-rose-950/40 dark:text-rose-300 text-xs font-medium"
            >
              移出档案库
            </button>

            <button
              type="button"
              onClick={() => handleExportCsv(true)}
              className="ui-btn-primary !h-8 !px-3 !text-xs"
            >
              导出所选 CSV
            </button>

            <button
              type="button"
              onClick={() => setSelectedIds([])}
              className="h-8 px-2 text-xs text-[#64748B] hover:text-[#0F172A] dark:hover:text-white"
            >
              取消
            </button>
          </div>
        </div>
      )}
        </div>

        {/* 右栏：360° 客户档案巡检内联挤压分栏 */}
        {drawerContact && (
          <CrmContactInspector
            contact={drawerContact}
            loading={drawerLoading}
            identities={drawerIdentities}
            followUps={drawerFollowUps}
            messages={drawerMessages}
            hasSharedMain={drawerHasMain}
            hasPrivateChannel={drawerHasPriv}
            hasWabaApi={drawerHasWaba}
            teamUsers={teamUsers}
            stageDict={stageDict}
            tagDict={tagDict}
            langDict={langDict}
            poolBusy={poolBusyId === drawerContact.id}
            currentIndex={inspectorIndex}
            totalCount={inspectorNavList.length}
            disableHotkeys={Boolean(lightboxUrl || createOpen || dictModalState.open)}
            onNavigatePrev={handleNavigatePrev}
            onNavigateNext={handleNavigateNext}
            onClose={closeDrawer}
            onOpenInInbox={openContactInInbox}
            onRemoveFromCrm={handleRemoveFromCrm}
            onPatch={patchContact}
            onTransferOwner={handleTransferOwner}
            onMovePool={handleMoveDrawerPool}
            onSubmitFollowUp={handleSubmitFollowUp}
            onOpenDictModal={openDictModal}
            onPreviewImage={setLightboxUrl}
          />
        )}
      </div>

      {/* 手动新建客户档案弹窗 */}
      {createOpen && (
        <div className="fixed inset-0 z-50 flex items-center justify-center p-4">
          <div
            onClick={() => setCreateOpen(false)}
            className="fixed inset-0 bg-slate-900/50 backdrop-blur-[1px]"
          />
          <div className="relative z-10 w-full max-w-xl ui-float overflow-hidden flex flex-col max-h-[90vh] animate-modal">
            <div className="px-5 py-4 border-b border-[#E2E8F0] dark:border-[#222B3C] flex items-center justify-between">
              <div>
                <h2 className="text-[15px] font-bold text-[#0F172A] dark:text-white">
                  新建客户档案（预建档防撞单）
                </h2>
                <p className="text-xs text-[#64748B] dark:text-[#94A3B8] mt-0.5">
                  同步注册 PN JID 身份标识，客户后续 WhatsApp 进线时自动合流归属
                </p>
              </div>
              <button
                type="button"
                onClick={() => setCreateOpen(false)}
                className="p-1.5 rounded-lg text-[#64748B] hover:bg-[#F1F5F9] dark:hover:bg-[#1E293B]"
              >
                <X className="w-4 h-4" />
              </button>
            </div>

            <form
              onSubmit={handleCreateSubmit}
              className="p-5 overflow-y-auto space-y-3.5 text-xs"
            >
              {createConflictId && (
                <div className="p-3 rounded-xl border border-amber-300 bg-amber-50 dark:border-amber-800 dark:bg-amber-950/40 flex items-center justify-between gap-2 text-amber-800 dark:text-amber-300">
                  <div className="flex items-center gap-2">
                    <AlertTriangle className="w-4 h-4 shrink-0" />
                    <span>检测到该手机号已存在客户档案，可直接跳转查看避免重复录单。</span>
                  </div>
                  <button
                    type="button"
                    onClick={() => {
                      const targetId = createConflictId;
                      setCreateOpen(false);
                      openContactDrawer(targetId);
                    }}
                    className="px-2.5 py-1 rounded-lg bg-amber-600 text-white font-semibold shrink-0"
                  >
                    查看已有档案
                  </button>
                </div>
              )}

              <div className="grid grid-cols-2 gap-3">
                <div>
                  <label className="block font-semibold text-[#0F172A] dark:text-white mb-1">
                    客户名称 / 称呼
                  </label>
                  <input
                    type="text"
                    value={createName}
                    onChange={(e) => setCreateName(e.target.value)}
                    placeholder="如：Carlos Mendes（留空默认用号码）"
                    className="ui-input !h-9 !text-xs w-full"
                  />
                </div>
                <div>
                  <label className="block font-semibold text-[#0F172A] dark:text-white mb-1">
                    WhatsApp 手机号 (带区号) <span className="text-rose-500">*</span>
                  </label>
                  <div className="relative">
                    <Phone className="w-3.5 h-3.5 text-[#94A3B8] absolute left-2.5 top-1/2 -translate-y-1/2" />
                    <input
                      required
                      type="text"
                      value={createPhone}
                      onChange={(e) => setCreatePhone(e.target.value)}
                      placeholder="+55 11 98765-1042"
                      className="ui-input !h-9 !pl-8 !text-xs w-full font-mono"
                    />
                  </div>
                </div>
              </div>

              <div className="grid grid-cols-2 gap-3">
                <div>
                  <label className="block font-semibold text-[#0F172A] dark:text-white mb-1">
                    电子邮箱
                  </label>
                  <div className="relative">
                    <Mail className="w-3.5 h-3.5 text-[#94A3B8] absolute left-2.5 top-1/2 -translate-y-1/2" />
                    <input
                      type="email"
                      value={createEmail}
                      onChange={(e) => setCreateEmail(e.target.value)}
                      placeholder="buyer@company.com"
                      className="ui-input !h-9 !pl-8 !text-xs w-full"
                    />
                  </div>
                </div>
                <div>
                  <label className="block font-semibold text-[#0F172A] dark:text-white mb-1">
                    国家 ISO 代码（选填，留空自动识别）
                  </label>
                  <input
                    type="text"
                    value={createCountry}
                    onChange={(e) => setCreateCountry(e.target.value)}
                    placeholder="如 BR / DE / AE（留空由区号推断）"
                    className="ui-input !h-9 !text-xs w-full"
                  />
                </div>
              </div>

              <div className="grid grid-cols-3 gap-3">
                <div>
                  <label className="block font-semibold text-[#0F172A] dark:text-white mb-1">
                    预指派负责人
                  </label>
                  <SelectField
                    compact
                    value={createOwnerId}
                    onChange={(e) => setCreateOwnerId(e.target.value)}
                  >
                    <option value="pool">放入公海待分配</option>
                    {teamUsers.map((u) => (
                      <option key={u.id} value={String(u.id)}>
                        {u.display_name}
                      </option>
                    ))}
                  </SelectField>
                </div>
                <div>
                  <label className="block font-semibold text-[#0F172A] dark:text-white mb-1">
                    初始阶段
                  </label>
                  <SelectField
                    compact
                    value={createStage}
                    onChange={(e) => setCreateStage(e.target.value)}
                  >
                    {stageDict.map((st) => (
                      <option key={st.key} value={st.key}>
                        {st.label}
                      </option>
                    ))}
                  </SelectField>
                </div>
                <div>
                  <label className="block font-semibold text-[#0F172A] dark:text-white mb-1">
                    线索定性
                  </label>
                  <SelectField
                    compact
                    value={createQual}
                    onChange={(e) => setCreateQual(e.target.value as QualStatus)}
                  >
                    <option value="key">重点</option>
                    <option value="valid">有效</option>
                    <option value="nurture">待培育</option>
                    <option value="unprocessed">未定级</option>
                    <option value="invalid">无效</option>
                  </SelectField>
                </div>
              </div>

              {/* 业务标签勾选 */}
              {tagDict.length > 0 && (
                <div className="space-y-1.5">
                  <label className="block font-semibold text-[#0F172A] dark:text-white">
                    初始业务标签
                  </label>
                  <div className="flex flex-wrap gap-1.5">
                    {tagDict.map((tg) => {
                      const active = createTags.includes(tg.label);
                      return (
                        <button
                          key={tg.label}
                          type="button"
                          onClick={() =>
                            setCreateTags((prev) =>
                              prev.includes(tg.label)
                                ? prev.filter((t) => t !== tg.label)
                                : [...prev, tg.label]
                            )
                          }
                          className={`px-2.5 py-1 rounded-full border text-xs font-medium transition-all ${
                            active
                              ? `${getColorMeta(tg.color).pillClass} ring-1 ring-current`
                              : 'border-[#E2E8F0] dark:border-[#2A3548] text-[#64748B]'
                          }`}
                        >
                          {active ? '✓ ' : '+ '}
                          {tg.label}
                        </button>
                      );
                    })}
                  </div>
                </div>
              )}

              <div>
                <label className="block font-semibold text-[#0F172A] dark:text-white mb-1">
                  固定备注
                </label>
                <textarea
                  rows={3}
                  value={createNotes}
                  onChange={(e) => setCreateNotes(e.target.value)}
                  placeholder="记录客户公司名称、采购品类、MOQ、目的港或展会来源等..."
                  className="w-full p-2.5 rounded-lg border border-[#CBD5E1]/90 dark:border-[#2A3548] bg-white dark:bg-[#0D121D] text-xs"
                />
              </div>

              <div className="pt-3 border-t border-[#E2E8F0] dark:border-[#222B3C] flex items-center justify-end gap-2">
                <button
                  type="button"
                  onClick={() => setCreateOpen(false)}
                  className="ui-btn-secondary !h-9 !px-4 !text-xs"
                >
                  取消
                </button>
                <button
                  type="submit"
                  disabled={createSubmitting}
                  className="ui-btn-primary !h-9 !px-4 !text-xs"
                >
                  {createSubmitting ? '保存中...' : '保存并建档'}
                </button>
              </div>
            </form>
          </div>
        </div>
      )}

      {/* 全屏高清头像灯箱 Lightbox */}
      {lightboxUrl && (
        <div
          onClick={() => setLightboxUrl(null)}
          className="fixed inset-0 z-[120] bg-slate-950/80 backdrop-blur-sm flex items-center justify-center p-6"
        >
          <div
            onClick={(e) => e.stopPropagation()}
            className="relative max-w-5xl max-h-[88vh] flex flex-col items-center gap-3"
          >
            <img
              src={lightboxUrl}
              alt="高清预览"
              className="max-h-[80vh] max-w-full rounded-xl shadow-2xl border border-white/15 object-contain bg-black/40"
            />
            <div className="flex items-center gap-2.5">
              <a
                href={lightboxUrl}
                download
                target="_blank"
                rel="noreferrer"
                className="h-8 px-3.5 rounded-lg bg-white/15 hover:bg-white/25 text-white text-xs font-medium inline-flex items-center gap-1.5 backdrop-blur-md transition-colors"
              >
                <Download className="w-3.5 h-3.5" />
                <span>下载原图</span>
              </a>
              <button
                type="button"
                onClick={() => setLightboxUrl(null)}
                className="h-8 px-3.5 rounded-lg bg-white/15 hover:bg-white/25 text-white text-xs font-medium inline-flex items-center gap-1.5 backdrop-blur-md transition-colors"
              >
                <X className="w-3.5 h-3.5" />
                <span>关闭预览 (Esc)</span>
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
};
