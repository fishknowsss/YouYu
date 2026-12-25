(() => {
  'use strict';

  /**
   * @typedef {'overview' | 'users' | 'config' | 'anomalies'} ViewName
   * @typedef {'config' | 'anomaly'} SectionGroup
   * @typedef {'hour' | 'day' | 'month'} TrendRange
   * @typedef {'totalBytes' | 'lastSeenAt' | 'name' | 'subscriptionState' | 'devices' | 'uploadBytes' | 'downloadBytes' | 'anomalies'} UserSortKey
   * @typedef {'createdAt' | 'uploadBytes' | 'downloadBytes'} AnomalySortKey
   * @typedef {'asc' | 'desc'} SortDirection
   * @typedef {'follow' | 'custom' | 'disabled'} UserConfigMode
   * @typedef {{ enabled?: boolean, revision?: number, message?: string, tone?: string, expiresAt?: string, acknowledgedCount?: number, deviceCount?: number }} UserNoticeSummary
   * @typedef {{ id?: string, name?: string, subscriptionState?: string, canEditManagedConfigOverride?: boolean | number | null, subscriptionNeedsReview?: boolean, subscriptionReviewSource?: 'global' | 'user', latestAppVersion?: string, appVersionReportedAt?: string, devices?: number, deviceRecords?: number, uploadBytes?: number, downloadBytes?: number, anomalies?: number, lastSeenAt?: string, notice?: UserNoticeSummary | null }} UserRecord
   * @typedef {{ userId?: string, userName?: string, deviceId?: string, deviceName?: string, date?: string, uploadBytes?: number, downloadBytes?: number, reason?: string, createdAt?: string }} AnomalyRecord
   * @typedef {{ trafficLimitBytes: number, uploadBytes: number, downloadBytes: number, usedBytes: number, remainingBytes: number, usagePercent: number, trafficPeriodStartedAt: string, trafficExpiresAt: string }} QuotaState
   * @typedef {{ key: string, label: string, uploadBytes: number, downloadBytes: number }} TrendPoint
   * @typedef {{ date?: string, deviceId?: string, deviceName?: string, uploadBytes?: number, downloadBytes?: number }} TrafficRow
   * @typedef {{ enabled?: boolean, canEditManagedConfig?: boolean, subscriptionUrl?: string | null, subscriptionNeedsReview?: boolean, subscriptionReviewSource?: 'global' | 'user', ruleProfile?: string, preferredRegion?: string, regionFallback?: string, version?: number }} AdminConfig
   * @typedef {{ deviceName?: string, acknowledgedAt?: string | null }} NoticeReceipt
   * @typedef {{ notice?: UserNoticeSummary | null, acknowledgements?: NoticeReceipt[], acknowledgedCount?: number, deviceCount?: number }} UserNoticeResponse
   * @typedef {{ targetUserId: string, conflict: boolean, source: UserRecord | null, target: UserRecord | null }} MergePreviewState
   * @typedef {Error & { status?: number, data?: Record<string, unknown> | null, sessionLocked?: boolean }} AdminApiError
   * @typedef {{ year: string, month: string, day: string, hour: string, minute: string, second: string }} ShanghaiDateParts
   */

  const GIB = 1073741824;
  const DEFAULT_TRAFFIC_LIMIT = 695784701952;
  const DEFAULT_TRAFFIC_PERIOD_START = '2026-08-12T00:25:00.000Z';
  const DEFAULT_TRAFFIC_EXPIRY = '2026-09-11T00:25:00.000Z';
  const SHANGHAI_TIME_ZONE = 'Asia/Shanghai';
  const ADMIN_API_PAGE_SIZE = 200;
  const ADMIN_API_MAX_ROWS = 5000;
  const USER_NOTICE_BROADCAST_MAX_USERS = 200;
  const USER_NOTICE_DEFAULT_DURATION_MINUTES = 10;
  const USER_NOTICE_MIN_DURATION_MINUTES = 5;
  const USER_NOTICE_MAX_DURATION_MINUTES = 10080;
  const USER_NOTICE_DURATION_STEP_MINUTES = 5;
  const STAT_KEYS = [
    'todayReported',
    'users',
    'devices',
    'upload',
    'download',
    'anomalies',
    'anomalyRecords',
    'anomalyUsers',
    'anomalyMaxUpload',
    'anomalyMaxDownload',
    'anomalyLatest'
  ];

  const shanghaiPartsFormatter = new Intl.DateTimeFormat('en-US', {
    timeZone: SHANGHAI_TIME_ZONE,
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
    hourCycle: 'h23'
  });

  /** @type {Record<ViewName, { title: string }>} */
  const viewMeta = {
    overview: { title: '服务概览' },
    users: { title: '用户管理' },
    config: { title: '全局配置' },
    anomalies: { title: '异常记录' }
  };

  /** @returns {QuotaState} */
  function createDefaultQuota() {
    return {
      trafficLimitBytes: DEFAULT_TRAFFIC_LIMIT,
      uploadBytes: 0,
      downloadBytes: 0,
      usedBytes: 0,
      remainingBytes: DEFAULT_TRAFFIC_LIMIT,
      usagePercent: 0,
      trafficPeriodStartedAt: DEFAULT_TRAFFIC_PERIOD_START,
      trafficExpiresAt: DEFAULT_TRAFFIC_EXPIRY
    };
  }

  /**
   * @type {{
   *   view: ViewName,
   *   users: UserRecord[],
   *   anomalies: AnomalyRecord[],
   *   quota: QuotaState,
   *   trafficTrend: {
   *     range: TrendRange,
   *     points: TrendPoint[],
   *     cache: Partial<Record<TrendRange, TrendPoint[]>>,
   *     error: string,
   *     requestSequence: number,
   *     activeIndex: number
   *   },
   *   userSort: { key: UserSortKey, direction: SortDirection },
   *   userPage: number,
   *   userPageSize: number,
   *   anomalySort: { key: AnomalySortKey, direction: SortDirection },
   *   anomalyPage: number,
   *   anomalyPageSize: number,
   *   activeUserId: string,
   *   activeUserName: string,
   *   activeUserTrafficRows: TrafficRow[],
   *   userTrafficPage: number,
   *   userTrafficPageSize: number,
   *   configSection: string,
   *   anomalySection: string,
   *   activeRequests: number,
   *   userLoadSequence: number,
   *   mergePreviewSequence: number,
   *   mergePreviewState: MergePreviewState | null,
   *   mergeRequestId: string,
   *   profileRequestId: string,
   *   noticeRequestId: string,
   *   broadcastUserIds: string[],
   *   broadcastRequestId: string,
   *   resetNoticesRequestId: string,
   *   resetNoticesUserKey: string,
   *   selectedUserIds: Set<string>
   * }}
   */
  const state = {
    view: 'overview',
    users: [],
    anomalies: [],
    quota: createDefaultQuota(),
    trafficTrend: {
      range: 'day',
      points: [],
      cache: {},
      error: '',
      requestSequence: 0,
      activeIndex: -1
    },
    userSort: { key: 'totalBytes', direction: 'desc' },
    userPage: 1,
    userPageSize: 10,
    anomalySort: { key: 'createdAt', direction: 'desc' },
    anomalyPage: 1,
    anomalyPageSize: 8,
    activeUserId: '',
    activeUserName: '',
    activeUserTrafficRows: [],
    userTrafficPage: 1,
    userTrafficPageSize: 8,
    configSection: 'global',
    anomalySection: 'records',
    activeRequests: 0,
    userLoadSequence: 0,
    mergePreviewSequence: 0,
    mergePreviewState: null,
    mergeRequestId: '',
    profileRequestId: '',
    noticeRequestId: '',
    broadcastUserIds: [],
    broadcastRequestId: '',
    resetNoticesRequestId: '',
    resetNoticesUserKey: '',
    selectedUserIds: new Set()
  };

  /**
   * @template {Element} T
   * @param {string} id
   * @param {new () => T} ctor
   * @returns {T}
   */
  function requireById(id, ctor) {
    const element = document.getElementById(id);
    if (!(element instanceof ctor)) throw new Error('缺少界面元素: #' + id);
    return element;
  }

  /**
   * @param {string} id
   * @returns {HTMLDialogElement}
   */
  function requireDialog(id) {
    return /** @type {HTMLDialogElement} */ (requireById(id, HTMLElement));
  }

  /**
   * @param {string} selector
   * @returns {HTMLElement[]}
   */
  function queryHtmlAll(selector) {
    return Array.from(document.querySelectorAll(selector)).filter(
      /** @returns {element is HTMLElement} */ (element) => element instanceof HTMLElement
    );
  }

  /**
   * @param {string} selector
   * @returns {HTMLButtonElement[]}
   */
  function queryButtonAll(selector) {
    return Array.from(document.querySelectorAll(selector)).filter(
      /** @returns {element is HTMLButtonElement} */ (element) => element instanceof HTMLButtonElement
    );
  }

  const adminShell = requireById('adminShell', HTMLElement);
  const adminWorkspace = requireById('adminWorkspace', HTMLElement);
  const authPanel = requireById('authPanel', HTMLFormElement);
  const tokenInput = requireById('token', HTMLInputElement);
  const loginButton = requireById('login', HTMLButtonElement);
  const changeTokenButton = requireById('changeToken', HTMLButtonElement);
  const refreshButton = requireById('refresh', HTMLButtonElement);
  const lockSessionButton = requireById('lockSession', HTMLButtonElement);
  const reviewLink = requireById('reviewSubscriptions', HTMLButtonElement);
  const clearSelection = requireById('clearSelection', HTMLButtonElement);
  const trendDown = requireById('trendDown', HTMLElement);
  const trendUp = requireById('trendUp', HTMLElement);
  const statusEl = requireById('status', HTMLElement);
  const pageTitle = requireById('pageTitle', HTMLElement);
  const toast = requireById('toast', HTMLElement);
  const usersBody = requireById('users', HTMLTableSectionElement);
  const userCountEl = requireById('userCount', HTMLElement);
  const userPageSummary = requireById('userPageSummary', HTMLElement);
  const userPagination = requireById('userPagination', HTMLElement);
  const userSearch = requireById('userSearch', HTMLInputElement);
  const userSubscriptionFilter = requireById('userSubscriptionFilter', HTMLSelectElement);
  const userAnomalyFilter = requireById('userAnomalyFilter', HTMLSelectElement);
  const userSortKey = requireById('userSortKey', HTMLSelectElement);
  const userSortDirection = requireById('userSortDirection', HTMLSelectElement);
  const anomaliesBody = requireById('anomalies', HTMLTableSectionElement);
  const anomalyCountEl = requireById('anomalyCount', HTMLElement);
  const anomalyPageSummary = requireById('anomalyPageSummary', HTMLElement);
  const anomalyPagination = requireById('anomalyPagination', HTMLElement);
  const anomalySearch = requireById('anomalySearch', HTMLInputElement);
  const anomalySortKey = requireById('anomalySortKey', HTMLSelectElement);
  const anomalySortDirection = requireById('anomalySortDirection', HTMLSelectElement);
  const userDrawer = requireDialog('userDrawer');
  const updatedAt = requireById('updatedAt', HTMLElement);
  const clearUserFilters = requireById('clearUserFilters', HTMLButtonElement);
  const clearAnomalyFilters = requireById('clearAnomalyFilters', HTMLButtonElement);
  const trafficMatch = requireById('trafficMatch', HTMLElement);
  const retryTrend = requireById('retryTrend', HTMLButtonElement);
  const batchResult = requireById('batchResult', HTMLElement);
  const broadcastNames = requireById('broadcastNames', HTMLElement);
  const noticeState = requireById('noticeState', HTMLElement);
  const refreshReceipts = requireById('refreshReceipts', HTMLButtonElement);
  const periodStatus = requireById('periodStatus', HTMLElement);
  const subscriptionOrigin = requireById('subscriptionOrigin', HTMLElement);
  /** @type {AnomalyRecord | undefined} */
  let inspectedAnomaly;
  let anomalyUserId = '';
  const drawerContent = requireById('drawerContent', HTMLElement);
  const detailsBody = requireById('details', HTMLTableSectionElement);
  const trafficPageSummary = requireById('trafficPageSummary', HTMLElement);
  const trafficPagination = requireById('trafficPagination', HTMLElement);
  const globalSubscriptionState = requireById('globalSubscriptionState', HTMLElement);
  const globalEnabledEl = requireById('globalEnabled', HTMLSelectElement);
  const globalCanEditManagedConfigEl = requireById('globalCanEditManagedConfig', HTMLSelectElement);
  const globalSubscriptionEl = requireById('globalSubscription', HTMLInputElement);
  const globalSubscriptionError = requireById('globalSubscriptionError', HTMLElement);
  const globalRuleProfileEl = requireById('globalRuleProfile', HTMLSelectElement);
  const globalPreferredRegionEl = requireById('globalPreferredRegion', HTMLSelectElement);
  const globalRegionFallbackEl = requireById('globalRegionFallback', HTMLSelectElement);
  const globalVersionEl = requireById('globalVersion', HTMLElement);
  const trafficLimitGbEl = requireById('trafficLimitGb', HTMLInputElement);
  const trafficPeriodStartedAtEl = requireById('trafficPeriodStartedAt', HTMLInputElement);
  const trafficExpiresAtEl = requireById('trafficExpiresAt', HTMLInputElement);
  const userSubscriptionState = requireById('userSubscriptionState', HTMLElement);
  const userModeEl = requireById('userMode', HTMLSelectElement);
  const userCanEditManagedConfigEl = requireById('userCanEditManagedConfig', HTMLSelectElement);
  const userSubscriptionEl = requireById('userSubscription', HTMLInputElement);
  const userSubscriptionError = requireById('userSubscriptionError', HTMLElement);
  const userRuleProfileEl = requireById('userRuleProfile', HTMLSelectElement);
  const userPreferredRegionEl = requireById('userPreferredRegion', HTMLSelectElement);
  const userRegionFallbackEl = requireById('userRegionFallback', HTMLSelectElement);
  const userProfileNameEl = requireById('userProfileName', HTMLInputElement);
  const userProfileNameError = requireById('userProfileNameError', HTMLElement);
  const userNoticeTone = requireById('userNoticeTone', HTMLSelectElement);
  const userNoticeMessage = requireById('userNoticeMessage', HTMLTextAreaElement);
  const userNoticeDuration = requireById('userNoticeDuration', HTMLInputElement);
  const userNoticeError = requireById('userNoticeError', HTMLElement);
  const userSelectionCount = requireById('userSelectionCount', HTMLElement);
  const selectVisibleUsers = requireById('selectVisibleUsers', HTMLInputElement);
  const selectFilteredUsers = requireById('selectFilteredUsers', HTMLButtonElement);
  const broadcastNoticeButton = requireById('broadcastNotice', HTMLButtonElement);
  const resetSelectedNoticesButton = requireById('resetSelectedNotices', HTMLButtonElement);
  const broadcastDialog = requireDialog('broadcastDialog');
  const broadcastNoticeForm = requireById('broadcastNoticeForm', HTMLFormElement);
  const broadcastTargetSummary = requireById('broadcastTargetSummary', HTMLElement);
  const broadcastNoticeTone = requireById('broadcastNoticeTone', HTMLSelectElement);
  const broadcastNoticeMessage = requireById('broadcastNoticeMessage', HTMLTextAreaElement);
  const broadcastNoticeDuration = requireById('broadcastNoticeDuration', HTMLInputElement);
  const broadcastNoticeError = requireById('broadcastNoticeError', HTMLElement);
  const noticeReceiptSummary = requireById('noticeReceiptSummary', HTMLElement);
  const noticeReceiptList = requireById('noticeReceiptList', HTMLUListElement);
  const mergeTargetEl = requireById('mergeTarget', HTMLSelectElement);
  const mergePreviewEl = requireById('mergePreview', HTMLElement);
  const mergePreviewSummary = requireById('mergePreviewSummary', HTMLElement);
  const mergeConflictEl = requireById('mergeConflict', HTMLElement);
  const mergeResolutionEl = requireById('mergeResolution', HTMLSelectElement);
  const previewMergeButton = requireById('previewMerge', HTMLButtonElement);
  const confirmMergeButton = requireById('confirmMerge', HTMLButtonElement);
  const confirmDialog = requireDialog('confirmDialog');
  const confirmText = requireById('confirmText', HTMLElement);
  const confirmPhraseWrap = requireById('confirmPhraseWrap', HTMLElement);
  const confirmPhrase = requireById('confirmPhrase', HTMLInputElement);
  const confirmAccept = requireById('confirmAccept', HTMLButtonElement);
  const closeUserDrawerButton = requireById('closeUserDrawer', HTMLButtonElement);
  const trafficTrendPlot = requireById('trafficTrendPlot', HTMLElement);
  const trafficTrendChart = requireById('trafficTrendChart', Element);
  const trafficTrendTooltip = requireById('trafficTrendTooltip', HTMLElement);
  const trafficTrendDescription = requireById('trafficTrendDescription', HTMLElement);
  const recentUsersBody = requireById('recentUsers', HTMLTableSectionElement);
  const recentAnomaliesBody = requireById('recentAnomalies', HTMLTableSectionElement);
  const trafficRankingEl = requireById('trafficRanking', HTMLElement);
  const configDistributionEl = requireById('configDistribution', HTMLElement);
  const anomalyDistributionEl = requireById('anomalyDistribution', HTMLElement);
  const otherAnomalyCountEl = requireById('otherAnomalyCount', HTMLElement);
  const activeUserInitialEl = requireById('activeUserInitial', HTMLElement);
  const activeUserNameEl = requireById('activeUserName', HTMLElement);
  const activeUserVersionEl = requireById('activeUserVersion', HTMLElement);
  const activeUserReportedAtEl = requireById('activeUserReportedAt', HTMLElement);
  const activeUserDevicesEl = requireById('activeUserDevices', HTMLElement);
  const activeUserRecordsEl = requireById('activeUserRecords', HTMLElement);
  const activeUserTrafficEl = requireById('activeUserTraffic', HTMLElement);
  const activeUserAnomaliesEl = requireById('activeUserAnomalies', HTMLElement);
  let toastTimer = 0;
  let viewportFrame = 0;
  /** @type {HTMLElement | null} */
  let drawerReturnFocus = null;
  let sessionSequence = 0;
  let sessionRequests = new AbortController();
  /** @type {AbortController | undefined} */
  let detailRequests;
  let editRevision = 0;
  let noticeRefresh = 0;
  let pendingWrites = 0;
  const globalForm = requireById('globalConfigForm', HTMLFormElement);
  const quotaForm = requireById('trafficLimitForm', HTMLFormElement);
  const personalForm = requireById('userConfigForm', HTMLFormElement);
  const profileForm = requireById('userProfileForm', HTMLFormElement);
  const noticeForm = requireById('userNoticeForm', HTMLFormElement);
  const personalForms = [personalForm, profileForm, noticeForm];
  const editors = [globalForm, quotaForm, ...personalForms];
  /** @type {Map<Element, string>} */
  const saved = new Map();

  /** @param {HTMLFormElement} form */
  function controls(form) {
    return Array.from(form.elements).filter(
      /** @returns {field is HTMLInputElement | HTMLSelectElement | HTMLTextAreaElement} */
      (field) =>
        field instanceof HTMLInputElement || field instanceof HTMLSelectElement || field instanceof HTMLTextAreaElement
    );
  }

  /** @param {HTMLFormElement} form */
  function capture(form) {
    for (const field of controls(form)) saved.set(field, field.value);
    delete form.dataset.dirty;
  }

  /** @param {HTMLFormElement} form */
  function hasDraft(form) {
    return controls(form).some((field) => saved.has(field) && saved.get(field) !== field.value);
  }

  /** @param {HTMLFormElement} form */
  function updateDraft(form) {
    if (hasDraft(form)) form.dataset.dirty = 'true';
    else delete form.dataset.dirty;
    if (form === globalForm) updateReviewLink();
  }

  for (const form of editors) {
    form.addEventListener('input', () => updateDraft(form));
    form.addEventListener('change', () => updateDraft(form));
  }

  function drawerBusy() {
    return Boolean(userDrawer.querySelector('[data-writing]'));
  }

  /** @param {() => void} proceed */
  function leaveUser(proceed) {
    if (drawerBusy()) return showToast('正在保存，请稍候');
    if (!state.activeUserId || !personalForms.some(hasDraft)) return proceed();
    const sequence = state.userLoadSequence;
    askConfirm('放弃对“' + state.activeUserName + '”尚未保存的修改？', '放弃').then((ok) => {
      if (ok && sequence === state.userLoadSequence) proceed();
    });
  }

  function markEdit() {
    editRevision += 1;
  }

  for (const root of [drawerContent, requireById('viewConfig', HTMLElement)]) {
    root.addEventListener('input', markEdit);
    root.addEventListener('change', markEdit);
  }
  window.addEventListener('pagehide', () => clearSession());

  let committedToken = '';

  authPanel.addEventListener('submit', (event) => {
    event.preventDefault();
    if (loginButton.disabled) return;
    const token = tokenInput.value.trim();
    if (committedToken && token) clearSession();
    runAction(loginButton, '验证中', () => authenticate(token));
  });
  changeTokenButton.addEventListener('click', () => setAuthPanelOpen(authPanel.hidden));
  refreshButton.addEventListener('click', () => runAction(refreshButton, '刷新中', () => loadAll(true)));
  lockSessionButton.addEventListener('click', () => {
    clearSession('已锁定，请重新输入管理令牌');
    showToast('已锁定');
  });
  document.addEventListener('keydown', (event) => {
    if (event.key !== 'Escape' || confirmDialog.open || broadcastDialog.open) return;
    if (!adminWorkspace.hidden && !authPanel.hidden) setAuthPanelOpen(false);
    else if (userDrawer.open && userDrawer.getAttribute('aria-modal') === 'false') {
      event.preventDefault();
      leaveUser(closeUserContext);
    }
  });
  userDrawer.addEventListener('cancel', (event) => {
    event.preventDefault();
    leaveUser(closeUserContext);
  });
  userDrawer.addEventListener('click', (event) => {
    if (event.target === userDrawer && event.clientX < userDrawer.getBoundingClientRect().left)
      leaveUser(closeUserContext);
  });
  broadcastDialog.addEventListener('cancel', (event) => {
    if (broadcastNoticeForm.inert) event.preventDefault();
  });
  document.addEventListener('pointerdown', (event) => {
    if (adminWorkspace.hidden || authPanel.hidden) return;
    const target = event.target instanceof Node ? event.target : null;
    if (target && !authPanel.contains(target) && !changeTokenButton.contains(target)) setAuthPanelOpen(false);
  });
  closeUserDrawerButton.addEventListener('click', () => leaveUser(closeUserContext));
  refreshReceipts.addEventListener('click', () =>
    runAction(refreshReceipts, '刷新中', () => refreshActiveUserNotice(true))
  );
  window.addEventListener('resize', scheduleViewportLayout);

  queryButtonAll('[data-view]').forEach((button) => {
    button.addEventListener('click', () => {
      const targetView = button.dataset.view;
      if (isViewName(targetView) && targetView !== state.view) leaveUser(() => setView(targetView));
    });
  });
  queryButtonAll('[data-go-config]').forEach((button) =>
    button.addEventListener('click', () => {
      state.configSection = 'quota';
      setView('config');
      syncSectionSwitcher('config');
      trafficLimitGbEl.focus();
    })
  );
  queryButtonAll('[data-go-users]').forEach((button) => button.addEventListener('click', () => showUsers('')));
  queryButtonAll('[data-go-anomalies]').forEach((button) => button.addEventListener('click', () => showAnomalies()));
  requireById('allRanking', HTMLButtonElement).addEventListener('click', () => {
    state.userSort = { key: 'totalBytes', direction: 'desc' };
    userSortKey.value = 'totalBytes';
    userSortDirection.value = 'desc';
    showUsers('');
  });
  clearUserFilters.addEventListener('click', () => showUsers(''));
  clearAnomalyFilters.addEventListener('click', () => showAnomalies());
  retryTrend.addEventListener('click', () => selectTrafficTrendRange(state.trafficTrend.range));
  bindSectionSwitcher('config');
  bindSectionSwitcher('anomaly');
  bindTrendRange();

  const trendControls = queryButtonAll('.trend-legend button');
  const trendMargins = { left: 50, right: 10, top: 13, bottom: 26 };
  /** @type {((index: number) => void) | undefined} */
  let drawTrendCursor;
  for (const button of trendControls) {
    button.addEventListener('click', () => {
      if (button.getAttribute('aria-disabled') === 'true') return;
      button.setAttribute('aria-pressed', String(button.getAttribute('aria-pressed') !== 'true'));
      state.trafficTrend.activeIndex = -1;
      renderTrafficTrend();
    });
  }
  trafficTrendPlot.addEventListener('pointermove', updateTrendPointer);
  trafficTrendPlot.addEventListener('pointerdown', updateTrendPointer);
  trafficTrendPlot.addEventListener('pointerleave', (event) => {
    if (event.pointerType !== 'touch') clearTrendCursor();
  });
  trafficTrendPlot.addEventListener('blur', clearTrendCursor);
  trafficTrendPlot.addEventListener('keydown', moveTrendKeyboardCursor);
  if (typeof window.ResizeObserver === 'function') {
    const trendResizeObserver = new window.ResizeObserver(() => renderTrafficTrend());
    trendResizeObserver.observe(trafficTrendPlot);
  }

  const saveGlobalButton = requireById('saveGlobal', HTMLButtonElement);
  const syncGlobalUsersButton = requireById('syncGlobalUsers', HTMLButtonElement);
  const saveTrafficLimitButton = requireById('saveTrafficLimit', HTMLButtonElement);
  const saveUserConfigButton = requireById('saveUserConfig', HTMLButtonElement);
  const resetUserConfigButton = requireById('resetUserConfig', HTMLButtonElement);
  const saveUserProfileButton = requireById('saveUserProfile', HTMLButtonElement);
  const saveUserNoticeButton = requireById('saveUserNotice', HTMLButtonElement);
  const clearUserNoticeButton = requireById('clearUserNotice', HTMLButtonElement);
  const confirmBroadcastNoticeButton = requireById('confirmBroadcastNotice', HTMLButtonElement);

  globalForm.addEventListener('submit', (event) => {
    event.preventDefault();
    runAction(saveGlobalButton, '保存中', saveGlobalConfig);
  });
  syncGlobalUsersButton.addEventListener('click', () => runAction(syncGlobalUsersButton, '清除中', syncGlobalUsers));
  quotaForm.addEventListener('submit', (event) => {
    event.preventDefault();
    runAction(saveTrafficLimitButton, '保存中', saveTrafficLimit);
  });
  personalForm.addEventListener('submit', (event) => {
    event.preventDefault();
    runAction(saveUserConfigButton, '保存中', saveUserConfig);
  });
  resetUserConfigButton.addEventListener('click', () => runAction(resetUserConfigButton, '重置中', resetUserConfig));
  profileForm.addEventListener('submit', (event) => {
    event.preventDefault();
    runAction(saveUserProfileButton, '保存中', saveUserProfile);
  });
  userProfileNameEl.addEventListener('input', () => {
    state.profileRequestId = '';
  });
  noticeForm.addEventListener('submit', (event) => {
    event.preventDefault();
    runAction(saveUserNoticeButton, '保存中', saveUserNotice);
  });
  clearUserNoticeButton.addEventListener('click', () => runAction(clearUserNoticeButton, '停用中', clearUserNotice));
  requireById('decreaseUserNoticeDuration', HTMLButtonElement).addEventListener('click', () =>
    adjustUserNoticeDuration(-USER_NOTICE_DURATION_STEP_MINUTES)
  );
  requireById('increaseUserNoticeDuration', HTMLButtonElement).addEventListener('click', () =>
    adjustUserNoticeDuration(USER_NOTICE_DURATION_STEP_MINUTES)
  );
  userNoticeTone.addEventListener('change', () => {
    state.noticeRequestId = '';
  });
  [userNoticeMessage, userNoticeDuration].forEach((element) =>
    element.addEventListener('input', () => {
      state.noticeRequestId = '';
    })
  );
  selectVisibleUsers.addEventListener('change', () => {
    toggleVisibleUserSelection(selectVisibleUsers.checked);
  });
  selectFilteredUsers.addEventListener('click', selectAllFilteredUsers);
  broadcastNoticeButton.addEventListener('click', openBroadcastDialog);
  resetSelectedNoticesButton.addEventListener('click', () =>
    runAction(resetSelectedNoticesButton, '停用中', resetSelectedNotices)
  );
  broadcastNoticeForm.addEventListener('submit', (event) => {
    event.preventDefault();
    runAction(confirmBroadcastNoticeButton, '发送中', submitBroadcastNotice);
  });
  requireById('cancelBroadcastNotice', HTMLButtonElement).addEventListener('click', closeBroadcastDialog);
  requireById('decreaseBroadcastNoticeDuration', HTMLButtonElement).addEventListener('click', () =>
    adjustBroadcastNoticeDuration(-USER_NOTICE_DURATION_STEP_MINUTES)
  );
  requireById('increaseBroadcastNoticeDuration', HTMLButtonElement).addEventListener('click', () =>
    adjustBroadcastNoticeDuration(USER_NOTICE_DURATION_STEP_MINUTES)
  );
  userModeEl.addEventListener('change', updateUserModeState);
  userCanEditManagedConfigEl.addEventListener('change', () =>
    runAction(null, '保存中', saveUserManagedConfigPermission)
  );
  userPreferredRegionEl.addEventListener('change', updateUserModeState);
  globalPreferredRegionEl.addEventListener('change', updateGlobalRegionFallbackState);
  mergeTargetEl.addEventListener('change', resetMergePreview);
  mergeResolutionEl.addEventListener('change', updateMergeConfirmState);
  previewMergeButton.addEventListener('click', () => runAction(previewMergeButton, '预览中', previewUserMerge));
  confirmMergeButton.addEventListener('click', () => runAction(confirmMergeButton, '合并中', mergeUsers));

  const drawerTabs = queryButtonAll('[data-drawer-tab]');
  drawerTabs.forEach((tab, index) => {
    tab.addEventListener('click', () => {
      const tabName = tab.dataset.drawerTab;
      if (tabName) setDrawerTab(tabName);
    });
    tab.addEventListener('keydown', (event) => {
      let targetIndex;
      if (event.key === 'ArrowRight' || event.key === 'ArrowDown') targetIndex = (index + 1) % drawerTabs.length;
      else if (event.key === 'ArrowLeft' || event.key === 'ArrowUp')
        targetIndex = (index - 1 + drawerTabs.length) % drawerTabs.length;
      else if (event.key === 'Home') targetIndex = 0;
      else if (event.key === 'End') targetIndex = drawerTabs.length - 1;
      else return;
      event.preventDefault();
      drawerTabs[targetIndex].click();
      drawerTabs[targetIndex].focus();
    });
  });
  queryButtonAll('[data-user-sort]').forEach((button) => {
    button.addEventListener('click', () => {
      const key = button.dataset.userSort;
      if (!isUserSortKey(key)) return;
      if (state.userSort.key === key) state.userSort.direction = state.userSort.direction === 'desc' ? 'asc' : 'desc';
      else {
        state.userSort.key = key;
        state.userSort.direction = key === 'name' || key === 'subscriptionState' ? 'asc' : 'desc';
      }
      userSortKey.value = state.userSort.key;
      userSortDirection.value = state.userSort.direction;
      state.userPage = 1;
      renderUsers();
    });
  });
  reviewLink.addEventListener('click', () =>
    leaveUser(() => {
      if (state.activeUserId) closeUserContext();
      if (globalSubscriptionEl.dataset.review === 'global') {
        state.configSection = 'global';
        setView('config');
        syncSectionSwitcher('config');
        globalSubscriptionEl.focus();
        return;
      }
      showUsers('待修复');
    })
  );

  /** @param {string} subscription */
  function showUsers(subscription) {
    userSearch.value = '';
    userSubscriptionFilter.value = subscription;
    userAnomalyFilter.value = '';
    setView('users');
    resetUserPageAndRender();
  }

  /** @param {string} [userId] @param {string} [name] */
  function showAnomalies(userId = '', name = '') {
    anomalyUserId = userId;
    anomalySearch.value = name;
    state.anomalySection = 'records';
    setView('anomalies');
    syncSectionSwitcher('anomaly');
    resetAnomalyPageAndRender();
  }

  clearSelection.addEventListener('click', () => {
    state.selectedUserIds.clear();
    renderUsers();
  });
  userSearch.addEventListener('input', resetUserPageAndRender);
  userSubscriptionFilter.addEventListener('change', resetUserPageAndRender);
  userAnomalyFilter.addEventListener('change', resetUserPageAndRender);
  userSortKey.addEventListener('change', () => {
    if (isUserSortKey(userSortKey.value)) {
      state.userSort.key = userSortKey.value;
      state.userPage = 1;
      renderUsers();
    }
  });
  userSortDirection.addEventListener('change', () => {
    state.userSort.direction = userSortDirection.value === 'asc' ? 'asc' : 'desc';
    state.userPage = 1;
    renderUsers();
  });
  anomalySearch.addEventListener('input', () => {
    anomalyUserId = '';
    resetAnomalyPageAndRender();
  });
  anomalySortKey.addEventListener('change', () => {
    if (isAnomalySortKey(anomalySortKey.value)) {
      state.anomalySort.key = anomalySortKey.value;
      state.anomalyPage = 1;
      renderAnomalies();
    }
  });
  anomalySortDirection.addEventListener('change', () => {
    state.anomalySort.direction = anomalySortDirection.value === 'asc' ? 'asc' : 'desc';
    state.anomalyPage = 1;
    renderAnomalies();
  });

  /** @param {string} token */
  async function authenticate(token) {
    tokenInput.value = '';
    if (!token) {
      if (!committedToken) clearSession('请输入管理令牌');
      tokenInput.focus();
      throw new Error('请输入管理令牌');
    }
    const session = sessionSequence;
    await loadAll(false, token);
    if (session !== sessionSequence) return;
    committedToken = token;
    setAuthenticated(true);
    setStatus('');
  }

  /** @param {boolean} value */
  function setAuthenticated(value) {
    adminWorkspace.hidden = !value;
    authPanel.hidden = value;
    refreshButton.disabled = !value;
    lockSessionButton.disabled = !value;
    lockSessionButton.hidden = !value;
    changeTokenButton.setAttribute('aria-expanded', authPanel.hidden ? 'false' : 'true');
  }

  /** @param {boolean} value */
  function setAuthPanelOpen(value) {
    authPanel.hidden = !value;
    changeTokenButton.setAttribute('aria-expanded', value ? 'true' : 'false');
    tokenInput.value = '';
    if (value) tokenInput.focus();
  }

  /** @param {string} [statusMessage] */
  function clearSession(statusMessage) {
    committedToken = '';
    sessionSequence += 1;
    sessionRequests.abort();
    sessionRequests = new AbortController();
    detailRequests?.abort();
    detailRequests = undefined;
    pendingWrites = 0;
    state.activeRequests = 0;
    adminShell.setAttribute('aria-busy', 'false');
    queryButtonAll('button[aria-busy="true"]').forEach((button) => {
      button.removeAttribute('aria-busy');
      button.disabled = false;
    });
    window.clearTimeout(toastTimer);
    toast.textContent = '';
    toast.classList.remove('is-visible');
    tokenInput.value = '';

    state.users = [];
    state.anomalies = [];
    state.quota = createDefaultQuota();
    state.trafficTrend = {
      range: 'day',
      points: [],
      cache: {},
      error: '',
      requestSequence: state.trafficTrend.requestSequence + 1,
      activeIndex: -1
    };
    state.userPage = 1;
    state.anomalyPage = 1;
    state.activeUserId = '';
    state.activeUserName = '';
    state.activeUserTrafficRows = [];
    state.userTrafficPage = 1;
    state.userLoadSequence += 1;
    state.mergePreviewSequence += 1;
    state.mergePreviewState = null;
    state.mergeRequestId = '';
    state.profileRequestId = '';
    state.noticeRequestId = '';
    state.broadcastUserIds = [];
    state.broadcastRequestId = '';
    state.resetNoticesRequestId = '';
    state.resetNoticesUserKey = '';
    state.selectedUserIds.clear();

    closeConfirmDialog();
    closeBroadcastDialog();
    broadcastTargetSummary.textContent = '发给 0 人';
    broadcastNoticeTone.value = 'info';
    broadcastNoticeDuration.value = String(USER_NOTICE_DEFAULT_DURATION_MINUTES);
    broadcastNoticeMessage.value = '';
    clearFieldError(broadcastNoticeMessage, broadcastNoticeError);
    broadcastNoticeDuration.removeAttribute('aria-invalid');

    drawerReturnFocus = null;
    drawerContent.hidden = true;

    closeDrawerOverlay();
    saved.clear();
    for (const form of editors) delete form.dataset.dirty;
    for (const el of queryHtmlAll('[data-writing]')) {
      el.inert = false;
      delete el.dataset.writing;
    }
    userCanEditManagedConfigEl.disabled = false;
    resetSensitiveDom();
    setView('overview');
    setAuthenticated(false);
    setStatus(statusMessage || '请输入管理令牌');
    tokenInput.focus();
  }

  function closeConfirmDialog() {
    confirmPhrase.value = '';
    confirmPhraseWrap.classList.add('hidden');
    confirmText.textContent = '';
    if (typeof confirmDialog.close === 'function' && confirmDialog.open) {
      confirmDialog.close('cancel');
    } else {
      confirmDialog.removeAttribute('open');
    }
    confirmDialog.returnValue = '';
  }

  function resetSensitiveDom() {
    updatedAt.hidden = true;
    updatedAt.textContent = periodStatus.textContent = subscriptionOrigin.textContent = '';
    trafficMatch.textContent = noticeState.textContent = batchResult.textContent = broadcastNames.textContent = '';
    batchResult.hidden = trafficMatch.hidden = true;
    inspectedAnomaly = undefined;
    anomalyUserId = '';
    reviewLink.hidden = true;
    reviewLink.textContent = '';
    trendUp.textContent = trendDown.textContent = '—';
    resetSubscription('global', {});
    resetSubscription('user', {});
    queryHtmlAll('[data-quota-caption]').forEach((element) => (element.textContent = '剩余流量'));
    queryHtmlAll('[data-quota-balance]').forEach((element) => element.classList.remove('danger-text'));
    STAT_KEYS.forEach((statKey) => setStat(statKey, '—'));
    queryHtmlAll('[data-quota-donut]').forEach((donut) => {
      donut.style.setProperty('--ring', '0');
      donut.classList.remove('warning', 'excess');
    });
    queryHtmlAll('[data-quota-percent]').forEach((element) => {
      element.textContent = '0%';
    });
    queryHtmlAll('[data-quota-limit], [data-quota-limit-value]').forEach((element) => {
      element.textContent = formatQuotaLimit(DEFAULT_TRAFFIC_LIMIT);
    });
    queryHtmlAll('[data-quota-used], [data-quota-balance], [data-quota-start], [data-quota-expiry]').forEach(
      (element) => {
        element.textContent = '—';
        element.title = '';
        element.classList.remove('danger-text');
      }
    );

    drawTrendCursor = undefined;
    for (const button of trendControls) button.setAttribute('aria-pressed', 'true');
    trafficTrendChart.replaceChildren();
    trafficTrendTooltip.replaceChildren();
    trafficTrendTooltip.hidden = true;
    trafficTrendDescription.textContent = '';
    syncTrendRange();

    recentUsersBody.closest('table')?.deleteCaption();
    recentUsersBody.replaceChildren();
    recentAnomaliesBody.closest('table')?.deleteCaption();
    recentAnomaliesBody.replaceChildren();
    trafficRankingEl.replaceChildren();
    configDistributionEl.replaceChildren();
    anomalyDistributionEl.replaceChildren();
    otherAnomalyCountEl.textContent = '0 条';

    usersBody.closest('table')?.deleteCaption();
    usersBody.replaceChildren();
    userCountEl.textContent = '0 个用户';
    userPageSummary.textContent = '0 条';
    userPagination.replaceChildren();
    userSearch.value = '';
    userSubscriptionFilter.value = '';
    userAnomalyFilter.value = '';
    userSelectionCount.textContent = '已选 0 人';
    clearSelection.disabled = true;
    selectVisibleUsers.checked = false;
    selectVisibleUsers.indeterminate = false;
    broadcastNoticeButton.disabled = true;
    resetSelectedNoticesButton.disabled = true;

    anomaliesBody.closest('table')?.deleteCaption();
    anomaliesBody.replaceChildren();
    anomalyCountEl.textContent = '0 条';
    anomalyPageSummary.textContent = '0 条';
    anomalyPagination.replaceChildren();
    anomalySearch.value = '';

    activeUserInitialEl.textContent = '—';
    activeUserNameEl.title = '';
    activeUserNameEl.textContent = '—';
    activeUserVersionEl.textContent = '未上报';
    activeUserReportedAtEl.textContent = '—';
    activeUserDevicesEl.textContent = '0';
    activeUserRecordsEl.textContent = '0';
    activeUserTrafficEl.textContent = '0 B';
    activeUserAnomaliesEl.textContent = '0';
    activeUserAnomaliesEl.classList.remove('danger-text');

    userModeEl.value = 'follow';
    userCanEditManagedConfigEl.value = 'inherit';
    userCanEditManagedConfigEl.options[0].text = '跟随全局';
    for (const field of [userRuleProfileEl, userPreferredRegionEl, userRegionFallbackEl]) {
      delete field.dataset.inherited;
      if (field.options[0].value === '') field.options[0].remove();
    }
    delete userSubscriptionEl.dataset.inherited;
    delete userCanEditManagedConfigEl.dataset.savedValue;
    userSubscriptionEl.value = '';
    clearFieldError(userSubscriptionEl, userSubscriptionError);
    userRuleProfileEl.value = 'ruleset';
    userPreferredRegionEl.value = 'jp';
    userRegionFallbackEl.value = 'global';
    updateUserModeState();
    userSubscriptionState.textContent = '跟随全局';
    userSubscriptionState.className = 'chip gray';

    userProfileNameEl.value = '';
    clearFieldError(userProfileNameEl, userProfileNameError);
    userNoticeTone.value = 'info';
    userNoticeMessage.value = '';
    userNoticeDuration.value = String(USER_NOTICE_DEFAULT_DURATION_MINUTES);
    clearFieldError(userNoticeMessage, userNoticeError);
    userNoticeDuration.removeAttribute('aria-invalid');
    noticeReceiptSummary.textContent = '0/0';
    noticeReceiptList.replaceChildren();
    detailsBody.closest('table')?.deleteCaption();
    detailsBody.replaceChildren();
    trafficPageSummary.textContent = '0 条';
    trafficPagination.replaceChildren();

    mergeTargetEl.replaceChildren();
    const placeholder = createTextElement('option', '', '选择保留的用户');
    if (placeholder instanceof HTMLOptionElement) placeholder.value = '';
    mergeTargetEl.appendChild(placeholder);
    resetMergePreview();

    globalEnabledEl.value = 'true';
    globalCanEditManagedConfigEl.value = 'true';
    globalSubscriptionEl.value = '';
    clearFieldError(globalSubscriptionEl, globalSubscriptionError);
    globalRuleProfileEl.value = 'ruleset';
    globalPreferredRegionEl.value = 'jp';
    globalRegionFallbackEl.value = 'global';
    updateGlobalRegionFallbackState();
    globalVersionEl.textContent = 'v1';
    setSubscriptionChip(globalSubscriptionState, '未配置');

    trafficLimitGbEl.value = formatEditableGb(DEFAULT_TRAFFIC_LIMIT);
    trafficPeriodStartedAtEl.value = '';
    trafficExpiresAtEl.value = '';
    trafficLimitGbEl.removeAttribute('aria-invalid');
    trafficPeriodStartedAtEl.removeAttribute('aria-invalid');
    trafficExpiresAtEl.removeAttribute('aria-invalid');
  }

  /** @param {ViewName} view */
  function setView(view) {
    if (state.view !== view) {
      toast.classList.remove('is-visible');
      maskLink('global');
      maskLink('user');
      document.documentElement.scrollTop = 0;
    }
    state.view = view;
    queryButtonAll('[data-view]').forEach((button) => {
      const current = button.dataset.view === view;
      button.classList.toggle('is-active', current);
      if (current) button.setAttribute('aria-current', 'page');
      else button.removeAttribute('aria-current');
    });
    queryHtmlAll('[data-view-panel]').forEach((panel) => {
      panel.hidden = panel.dataset.viewPanel !== view;
    });
    pageTitle.textContent = viewMeta[view].title;
    setStatus('');
    if ((view !== 'users' || !userDrawer.open) && (state.activeUserId || detailRequests)) {
      drawerReturnFocus = null;
      closeUserContext();
    }
    scheduleViewportLayout();
  }

  /**
   * @param {SectionGroup} group
   * @returns {string}
   */
  function getSectionState(group) {
    if (group === 'config') return state.configSection;
    return state.anomalySection;
  }

  /**
   * @param {SectionGroup} group
   * @param {string} value
   */
  function setSectionState(group, value) {
    if (group === 'config') state.configSection = value;
    else state.anomalySection = value;
  }

  /** @param {SectionGroup} group */
  function bindSectionSwitcher(group) {
    const buttons = queryButtonAll('[data-' + group + '-section]');
    const panes = queryHtmlAll('[data-' + group + '-pane]');
    buttons.forEach((button, index) => {
      const value = button.getAttribute('data-' + group + '-section') || '';
      const pane = panes.find((candidate) => candidate.getAttribute('data-' + group + '-pane') === value);
      if (value) {
        button.id = group + '-tab-' + value;
        button.setAttribute('aria-controls', group + '-panel-' + value);
      }
      if (pane && value) {
        pane.id = group + '-panel-' + value;
        pane.setAttribute('role', 'tabpanel');
        pane.setAttribute('aria-labelledby', button.id);
      }
      button.addEventListener('click', () => {
        if (!value) return;
        if (group === 'config') maskLink('global');
        setSectionState(group, value);
        syncSectionSwitcher(group);
      });
      button.addEventListener('keydown', (event) => {
        let targetIndex;
        if (event.key === 'ArrowRight' || event.key === 'ArrowDown') targetIndex = (index + 1) % buttons.length;
        else if (event.key === 'ArrowLeft' || event.key === 'ArrowUp')
          targetIndex = (index - 1 + buttons.length) % buttons.length;
        else if (event.key === 'Home') targetIndex = 0;
        else if (event.key === 'End') targetIndex = buttons.length - 1;
        else return;
        event.preventDefault();
        buttons[targetIndex].click();
        buttons[targetIndex].focus();
      });
    });
  }

  function bindTrendRange() {
    const buttons = queryButtonAll('[data-trend-range]');
    buttons.forEach((button, index) => {
      button.addEventListener('click', () => {
        const range = button.dataset.trendRange;
        if (isTrendRange(range)) selectTrafficTrendRange(range);
      });
      button.addEventListener('keydown', (event) => {
        let targetIndex;
        if (event.key === 'ArrowRight' || event.key === 'ArrowDown') targetIndex = (index + 1) % buttons.length;
        else if (event.key === 'ArrowLeft' || event.key === 'ArrowUp')
          targetIndex = (index - 1 + buttons.length) % buttons.length;
        else if (event.key === 'Home') targetIndex = 0;
        else if (event.key === 'End') targetIndex = buttons.length - 1;
        else return;
        event.preventDefault();
        buttons[targetIndex].click();
        buttons[targetIndex].focus();
      });
    });
  }

  function syncTrendRange() {
    queryButtonAll('[data-trend-range]').forEach((button) => {
      const selected = button.dataset.trendRange === state.trafficTrend.range;
      button.classList.toggle('is-active', selected);
      button.setAttribute('aria-selected', selected ? 'true' : 'false');
      button.tabIndex = selected ? 0 : -1;
    });
  }

  /** @param {TrendRange} range */
  async function selectTrafficTrendRange(range) {
    if (!committedToken || (range === state.trafficTrend.range && !state.trafficTrend.error)) return;
    const session = sessionSequence;
    const sequence = ++state.trafficTrend.requestSequence;
    state.trafficTrend.range = range;
    state.trafficTrend.activeIndex = -1;
    state.trafficTrend.error = '';
    state.trafficTrend.points = state.trafficTrend.cache[range] || [];
    syncTrendRange();
    renderTrafficTrend();
    if (!state.trafficTrend.cache[range]) {
      try {
        const points = await fetchTrafficTrend(undefined, range);
        if (session !== sessionSequence || sequence !== state.trafficTrend.requestSequence) return;
        applyTrafficTrend(range, points);
        renderTrafficTrend();
      } catch (error) {
        if (isSessionLockedError(error) || session !== sessionSequence) return;
        if (isAuthError(error)) {
          showToast(formatAdminError(error), true);
          return;
        }
        if (sequence !== state.trafficTrend.requestSequence) return;
        state.trafficTrend.error = '暂时无法加载';
        renderTrafficTrend();
      }
    }
  }

  /** @param {SectionGroup} group */
  function syncSectionSwitcher(group) {
    const active = getSectionState(group);
    const compact = mediaMatches('(max-width: 1000px)');
    queryButtonAll('[data-' + group + '-section]').forEach((button) => {
      const selected = button.getAttribute('data-' + group + '-section') === active;
      button.classList.toggle('is-active', selected);
      button.setAttribute('aria-selected', selected ? 'true' : 'false');
      button.tabIndex = selected ? 0 : -1;
    });
    queryHtmlAll('[data-' + group + '-pane]').forEach((pane) => {
      pane.hidden = compact && pane.getAttribute('data-' + group + '-pane') !== active;
    });
  }

  function getViewportProfile() {
    const width = window.innerWidth || document.documentElement.clientWidth || 1280;
    const height = window.innerHeight || document.documentElement.clientHeight || 850;
    const available = height - (width > 1000 ? 318 : width > 820 ? 354 : 468);
    const profile = {
      users: Math.max(6, Math.min(25, Math.floor(available / 46))),
      anomalies: Math.max(5, Math.min(20, Math.floor((available - 94) / 46))),
      traffic: Math.max(4, Math.min(14, Math.floor((height - 365) / (width < 520 ? 72 : 42))))
    };
    return profile;
  }

  /**
   * @param {number} page
   * @param {number} oldSize
   * @param {number} newSize
   * @returns {number}
   */
  function pageFromAnchor(page, oldSize, newSize) {
    const anchor = Math.max(0, (Math.max(1, page) - 1) * Math.max(1, oldSize));
    return Math.floor(anchor / Math.max(1, newSize)) + 1;
  }

  function scheduleViewportLayout() {
    if (viewportFrame) return;
    const requestFrame =
      typeof window.requestAnimationFrame === 'function'
        ? window.requestAnimationFrame.bind(window)
        : /** @param {FrameRequestCallback} callback */ (callback) => window.setTimeout(callback, 0);
    viewportFrame = requestFrame(() => {
      viewportFrame = 0;
      applyViewportLayout();
    });
  }

  function applyViewportLayout() {
    const profile = getViewportProfile();
    let usersChanged = false;
    let anomaliesChanged = false;
    let trafficChanged = false;
    if (profile.users !== state.userPageSize) {
      state.userPage = pageFromAnchor(state.userPage, state.userPageSize, profile.users);
      state.userPageSize = profile.users;
      usersChanged = true;
    }
    if (profile.anomalies !== state.anomalyPageSize) {
      state.anomalyPage = pageFromAnchor(state.anomalyPage, state.anomalyPageSize, profile.anomalies);
      state.anomalyPageSize = profile.anomalies;
      anomaliesChanged = true;
    }
    if (profile.traffic !== state.userTrafficPageSize) {
      const match = inspectedAnomaly ? state.activeUserTrafficRows.findIndex(matchesAnomaly) : -1;
      state.userTrafficPage =
        match >= 0 && Math.floor(match / state.userTrafficPageSize) + 1 === state.userTrafficPage
          ? Math.floor(match / profile.traffic) + 1
          : pageFromAnchor(state.userTrafficPage, state.userTrafficPageSize, profile.traffic);
      state.userTrafficPageSize = profile.traffic;
      trafficChanged = true;
    }
    syncDrawerMode();
    syncSectionSwitcher('config');
    syncSectionSwitcher('anomaly');
    syncTrendRange();
    if (state.view === 'overview') renderTrafficTrend();
    renderDashboardMetrics();
    renderAnomalySummary();
    if (usersChanged) renderUsers();
    if (anomaliesChanged) renderAnomalies();
    if (trafficChanged) renderUserTrafficPage();
  }

  /**
   * @param {string} query
   * @returns {boolean}
   */
  function mediaMatches(query) {
    return typeof window.matchMedia === 'function' ? window.matchMedia(query).matches : false;
  }

  /**
   * @template T
   * @param {HTMLButtonElement | null} button
   * @param {string} loadingText
   * @param {() => Promise<T>} action
   * @returns {Promise<T | undefined>}
   */
  async function runAction(button, loadingText, action) {
    if (button && button.disabled) return undefined;
    const scope =
      button === loginButton || button === refreshButton || button === refreshReceipts || button === previewMergeButton
        ? null
        : button?.closest('form, .merge-zone, .config-panel, .users-selection') ||
          (action === saveUserManagedConfigPermission ? personalForm : null);
    const region = scope instanceof HTMLElement ? scope : null;
    if (region) {
      if (document.querySelector('[data-writing]')) {
        showToast('请等待上一次保存完成后再提交');
        if (action === saveUserManagedConfigPermission)
          userCanEditManagedConfigEl.value = userCanEditManagedConfigEl.dataset.savedValue || 'inherit';
        return;
      }
      region.dataset.writing = '';
      region.inert = true;
      if (userDrawer.contains(region)) userCanEditManagedConfigEl.disabled = true;
      updateReviewLink();
    }
    const session = sessionSequence;
    state.activeRequests += 1;
    adminShell.setAttribute('aria-busy', 'true');
    if (button) {
      button.disabled = true;
      button.setAttribute('aria-busy', 'true');
    }
    setStatus(loadingText);
    try {
      return await action();
    } catch (error) {
      if (isSessionLockedError(error) || session !== sessionSequence) return undefined;
      const message = formatAdminError(error);
      if (region) region.inert = false;
      if (button === confirmBroadcastNoticeButton) {
        if (isApiError(error) && error.status === 400) setBroadcastRetry(false);
        broadcastNoticeError.textContent = message;
      }
      if (region === quotaForm)
        controls(quotaForm)
          .find((field) => field.hasAttribute('aria-invalid'))
          ?.focus();
      if (isApiError(error) && error.data?.code === 'INVALID_SUBSCRIPTION_URL') {
        if (button === saveGlobalButton) setFieldError(globalSubscriptionEl, globalSubscriptionError, message);
        if (button === saveUserConfigButton) setFieldError(userSubscriptionEl, userSubscriptionError, message);
      }
      setStatus(message);
      showToast(message, true);
      return undefined;
    } finally {
      if (session === sessionSequence) {
        if (region) {
          region.inert = false;
          delete region.dataset.writing;
          if (userDrawer.contains(region)) userCanEditManagedConfigEl.disabled = false;
          updateReviewLink();
          if (button === confirmMergeButton && state.mergePreviewState?.conflict && !mergeResolutionEl.value)
            mergeResolutionEl.focus();
        }
        if (statusEl.textContent === loadingText) setStatus('');
        finishAction(button);
      }
    }
  }

  /** @param {HTMLButtonElement | null} button */
  function finishAction(button) {
    state.activeRequests -= 1;
    adminShell.setAttribute('aria-busy', state.activeRequests ? 'true' : 'false');
    if (button) {
      button.removeAttribute('aria-busy');
      if (button === refreshButton || button === lockSessionButton) button.disabled = adminWorkspace.hidden;
      else if (button === syncGlobalUsersButton) updateReviewLink();
      else if (
        button === clearUserNoticeButton ||
        button === resetUserConfigButton ||
        button === saveUserConfigButton
      ) {
        if (button === clearUserNoticeButton) button.disabled = button.hidden;
        else {
          resetUserConfigButton.disabled = saved.get(userModeEl) === 'follow';
          updateUserModeState();
        }
      } else if (button === broadcastNoticeButton || button === resetSelectedNoticesButton) {
        button.disabled =
          adminWorkspace.hidden ||
          !state.selectedUserIds.size ||
          state.selectedUserIds.size > USER_NOTICE_BROADCAST_MAX_USERS;
      } else if (button === previewMergeButton) {
        button.disabled = adminWorkspace.hidden || !state.activeUserId || !mergeTargetEl.value;
      } else if (button !== confirmMergeButton) {
        button.disabled = false;
      }
    }
    updateMergeConfirmState();
  }

  /**
   * @param {string} path
   * @param {RequestInit} [options]
   * @param {string} [tokenOverride]
   * @returns {Promise<Record<string, unknown>>}
   */
  async function api(path, options, tokenOverride) {
    const session = sessionSequence;
    const token = tokenOverride || committedToken;
    if (!token) throw createSessionLockedError();
    const headers = Object.assign(
      { authorization: 'Bearer ' + token },
      options && options.headers ? options.headers : {}
    );
    const signal = options?.signal || sessionRequests.signal;
    if (signal.aborted) throw createSessionLockedError();
    const writing = options?.method === 'POST';
    if (writing) {
      pendingWrites += 1;
      markEdit();
    }
    let response;
    let text;
    try {
      const request = new AbortController();
      const abort = () => request.abort();
      signal.addEventListener('abort', abort, { once: true });
      const timeout = window.setTimeout(abort, 30000);
      try {
        response = await fetch(path, { ...options, headers, signal: request.signal });
        if (signal.aborted || session !== sessionSequence) throw createSessionLockedError();
        text = await response.text();
      } catch {
        if (signal.aborted || session !== sessionSequence) throw createSessionLockedError();
        throw new Error(writing ? '未收到保存结果，请刷新核对' : '网络连接中断或超时，请重试');
      } finally {
        window.clearTimeout(timeout);
        signal.removeEventListener('abort', abort);
      }
    } finally {
      if (writing && session === sessionSequence) pendingWrites -= 1;
    }
    if (signal.aborted || session !== sessionSequence) throw createSessionLockedError();
    const data = parseJson(text);
    if (!response.ok) {
      const error = /** @type {AdminApiError} */ (new Error(formatApiError(response.status, data)));
      error.status = response.status;
      error.data = data;
      if (response.status === 401 || response.status === 403) {
        clearSession(error.message);
      }
      throw error;
    }
    if (!data) throw new Error('服务器返回的数据无效，请刷新核对');
    return data;
  }

  /**
   * @template T
   * @param {string} path
   * @param {string} field
   * @param {string} [tokenOverride]
   * @param {AbortSignal} [signal]
   * @returns {Promise<T[]>}
   */
  async function loadPagedCollection(path, field, tokenOverride, signal) {
    const session = sessionSequence;
    /** @type {T[]} */
    const rows = [];
    let offset = 0;
    while (true) {
      const separator = path.includes('?') ? '&' : '?';
      const data = await api(
        path + separator + 'limit=' + ADMIN_API_PAGE_SIZE + '&offset=' + offset,
        { signal },
        tokenOverride
      );
      if (session !== sessionSequence) throw createSessionLockedError();
      const rawBatch = data[field];
      const batch = Array.isArray(rawBatch) ? /** @type {T[]} */ (rawBatch) : [];
      if (batch.length > ADMIN_API_PAGE_SIZE || rows.length + batch.length > ADMIN_API_MAX_ROWS) {
        throw new Error('返回数据超过安全上限，请先减少数据范围');
      }
      rows.push(...batch);
      const page = asRecord(data.page);
      if (!page || page.hasMore !== true) return rows;
      const nextOffset = Number(page.nextOffset);
      if (!Number.isSafeInteger(nextOffset) || nextOffset <= offset || batch.length === 0) {
        throw new Error('分页响应无效，请稍后重试');
      }
      offset = nextOffset;
    }
  }

  /**
   * @param {boolean} refreshActive
   * @param {string} [tokenOverride]
   */
  async function loadAll(refreshActive, tokenOverride) {
    if (refreshActive && (pendingWrites || document.querySelector('[data-writing]'))) {
      setStatus('正在保存，请稍后刷新');
      return;
    }
    const session = sessionSequence;
    if (refreshActive && [globalForm, quotaForm].some(hasDraft)) {
      const accepted = await askConfirm('刷新将放弃未保存的修改，继续刷新？', '刷新');
      if (!accepted || session !== sessionSequence) return;
    }
    const edits = editRevision;
    const userSequence = state.userLoadSequence;
    const isInitialLogin = Boolean(tokenOverride && adminWorkspace.hidden);
    const keepPersonal = personalForms.some(hasDraft);
    const selectedId = refreshActive && !detailRequests ? state.activeUserId : '';
    const requestedRange = state.trafficTrend.range;
    const trendSequence = state.trafficTrend.requestSequence;
    try {
      const configData = await api('/api/admin/config', undefined, tokenOverride);
      if (session !== sessionSequence) return;
      const trendRequest = fetchTrafficTrend(tokenOverride, requestedRange).catch((error) => {
        if (isAuthError(error) || isSessionLockedError(error)) throw error;
        return null;
      });
      const [users, anomalies, trafficLimitData, trendPoints] = await Promise.all([
        /** @type {Promise<UserRecord[]>} */ (loadPagedCollection('/api/admin/users', 'users', tokenOverride)),
        /** @type {Promise<AnomalyRecord[]>} */ (
          loadPagedCollection('/api/admin/anomalies', 'anomalies', tokenOverride)
        ),
        api('/api/admin/traffic-limit', undefined, tokenOverride),
        trendRequest
      ]);
      if (session !== sessionSequence) return;
      if (refreshActive && editRevision !== edits) {
        setStatus('已保留编辑内容，请稍后刷新');
        return;
      }
      if (tokenOverride) committedToken = tokenOverride;
      if (refreshActive && trendSequence === state.trafficTrend.requestSequence) state.trafficTrend.cache = {};
      if (isInitialLogin || refreshActive || !hasDraft(globalForm)) applyGlobalConfig(configData);
      applyUsers(users);
      applyAnomalies(anomalies);
      if (isInitialLogin || refreshActive || !hasDraft(quotaForm)) applyTrafficLimit(trafficLimitData);
      if (trendSequence === state.trafficTrend.requestSequence) {
        if (trendPoints) {
          applyTrafficTrend(requestedRange, trendPoints);
        } else {
          state.trafficTrend.points = [];
          state.trafficTrend.error = '暂时无法加载';
          state.trafficTrend.activeIndex = -1;
        }
      }
      updatedAt.textContent = '更新于 ' + formatTime(new Date().toISOString()).slice(-8);
      updatedAt.hidden = false;
      renderAll();
      if (selectedId && isCurrentUserContext(selectedId, userSequence)) {
        const selected = state.users.find((user) => user.id === selectedId);
        if (selected && selected.id) {
          if (keepPersonal) renderUserProfile(selected);
          else await loadUserOverview(selected.id, selected.name || '未命名', true);
          if (session !== sessionSequence || editRevision !== edits || state.activeUserId !== selectedId) return;
        } else {
          closeUserContext();
        }
      }
      setStatus('');
      if (refreshActive) showToast(keepPersonal ? '列表已刷新，已保留个人草稿' : '已刷新');
      scheduleViewportLayout();
    } catch (error) {
      if (isInitialLogin && session === sessionSequence) {
        const message = formatAdminError(error);
        clearSession(message);
        showToast(message, true);
      }
      throw error;
    }
  }

  /** @param {Record<string, unknown>} data */
  function applyGlobalConfig(data) {
    const config = /** @type {AdminConfig} */ (asRecord(data.config) || {});
    globalEnabledEl.value = config.enabled === false ? 'false' : 'true';
    globalCanEditManagedConfigEl.value = config.canEditManagedConfig === false ? 'false' : 'true';
    resetSubscription('global', config);
    globalRuleProfileEl.value = normalizeRuleProfile(config.ruleProfile);
    globalPreferredRegionEl.value = normalizePreferredRegion(config.preferredRegion);
    globalRegionFallbackEl.value = normalizeRegionFallback(config.regionFallback);
    updateGlobalRegionFallbackState();
    globalVersionEl.textContent = 'v' + (positiveNumber(config.version) || 1);
    capture(globalForm);
    setGlobalSubscriptionState(config);
  }

  /** @param {UserRecord[]} users */
  function applyUsers(users) {
    state.users = users;
    updateReviewLink();
    if (state.activeUserId) populateMergeTargets();
    if (state.mergePreviewState) resetMergePreview();
  }

  /** @param {AnomalyRecord[]} anomalies */
  function applyAnomalies(anomalies) {
    state.anomalies = anomalies;
  }

  /** @param {Record<string, unknown>} data */
  function applyTrafficLimit(data) {
    const limit = positiveNumber(data.trafficLimitBytes) || DEFAULT_TRAFFIC_LIMIT;
    state.quota = {
      trafficLimitBytes: limit,
      uploadBytes: nonNegativeNumber(data.uploadBytes),
      downloadBytes: nonNegativeNumber(data.downloadBytes),
      usedBytes: nonNegativeNumber(data.usedBytes),
      remainingBytes: nonNegativeNumber(data.remainingBytes),
      usagePercent: nonNegativeNumber(data.usagePercent),
      trafficPeriodStartedAt: normalizeTrafficPeriodStart(data.trafficPeriodStartedAt),
      trafficExpiresAt: normalizeTrafficExpiry(data.trafficExpiresAt)
    };
    trafficLimitGbEl.value = formatEditableGb(limit);
    trafficPeriodStartedAtEl.value = formatShanghaiDateTimeInput(state.quota.trafficPeriodStartedAt);
    trafficExpiresAtEl.value = formatShanghaiDateTimeInput(state.quota.trafficExpiresAt);
    for (const field of controls(quotaForm)) field.removeAttribute('aria-invalid');
    capture(quotaForm);
  }

  /**
   * @param {TrendRange} requestedRange
   * @param {TrendPoint[]} points
   */
  function applyTrafficTrend(requestedRange, points) {
    state.trafficTrend.cache[requestedRange] = points;
    if (requestedRange !== state.trafficTrend.range) return;
    state.trafficTrend.points = points;
    state.trafficTrend.error = '';
    state.trafficTrend.activeIndex = -1;
  }

  /** @param {string} [tokenOverride] */
  async function loadUsers(tokenOverride) {
    const session = sessionSequence;
    /** @type {UserRecord[]} */
    const users = await loadPagedCollection('/api/admin/users', 'users', tokenOverride).catch((error) => {
      if (isSessionLockedError(error) || isAuthError(error)) throw error;
      throw new Error('操作已提交，用户列表未更新，请刷新核对');
    });
    if (session !== sessionSequence) return;
    applyUsers(users);
  }

  /**
   * @param {string | undefined} tokenOverride
   * @param {TrendRange} requestedRange
   * @returns {Promise<TrendPoint[]>}
   */
  async function fetchTrafficTrend(tokenOverride, requestedRange) {
    const data = await api(
      '/api/admin/traffic-trend?range=' + encodeURIComponent(requestedRange),
      undefined,
      tokenOverride
    );
    const rawPoints = Array.isArray(data.points) ? data.points : [];
    return rawPoints.map(normalizeTrendPoint).filter(/** @returns {point is TrendPoint} */ (point) => point !== null);
  }

  function renderAll() {
    renderDashboardMetrics();
    renderQuota();
    renderTrafficTrend();
    renderTrafficRanking();
    renderRecentUsers();
    renderRecentAnomalies();
    renderUsers();
    renderConfigDistribution();
    renderAnomalySummary();
    renderAnomalyDistribution();
    renderAnomalies();
  }

  function renderDashboardMetrics() {
    const totals = aggregateUsers();
    const compactValues = (window.innerWidth || document.documentElement.clientWidth || 1280) <= 430;
    const todayKey = shanghaiDateKey(new Date());
    const todayReported = state.users.filter((user) => shanghaiDateKey(user.lastSeenAt) === todayKey).length;
    setStat('todayReported', String(todayReported));
    setStat('users', String(state.users.length));
    setStat('devices', String(totals.devices));
    setStat('upload', compactValues ? formatCompactBytes(totals.upload) : formatBytes(totals.upload));
    setStat('download', compactValues ? formatCompactBytes(totals.download) : formatBytes(totals.download));
    setStat('anomalies', String(totals.anomalies));
  }

  function renderQuota() {
    const quota = state.quota;
    const expired = dateValue(quota.trafficExpiresAt) <= Date.now();
    const future = dateValue(quota.trafficPeriodStartedAt) > Date.now();
    periodStatus.textContent = expired
      ? '已到期'
      : future
        ? '未开始'
        : formatQuotaExpiryTitle(quota.trafficExpiresAt).split('，')[1];
    periodStatus.classList.toggle('danger-text', expired);
    const extra = Math.max(0, quota.usedBytes - quota.trafficLimitBytes);
    const percent = extra ? (quota.usedBytes / quota.trafficLimitBytes) * 100 : quota.usagePercent;
    const ring = Math.min(100, Math.max(0, percent));
    queryHtmlAll('[data-quota-donut]').forEach((donut) => {
      donut.style.setProperty('--ring', String(ring));
      donut.classList.toggle('warning', percent >= 80);
      donut.classList.toggle('excess', extra > 0);
    });
    queryHtmlAll('[data-quota-percent]').forEach((element) => {
      element.textContent = formatPercent(percent);
    });
    queryHtmlAll('[data-quota-limit]').forEach((element) => {
      element.textContent = formatQuotaLimit(quota.trafficLimitBytes);
    });
    queryHtmlAll('[data-quota-used]').forEach((element) => {
      element.textContent = formatBytes(quota.usedBytes);
    });
    queryHtmlAll('[data-quota-limit-value]').forEach((element) => {
      element.textContent = formatQuotaLimit(quota.trafficLimitBytes);
    });
    queryHtmlAll('[data-quota-balance]').forEach((element) => {
      element.textContent = formatBytes(extra || quota.remainingBytes);
      element.classList.toggle('danger-text', extra > 0);
    });
    queryHtmlAll('[data-quota-caption]').forEach((element) => {
      element.textContent = extra ? '已超出' : '剩余流量';
    });
    queryHtmlAll('[data-quota-start]').forEach((element) => {
      element.textContent = formatShanghaiDateTime(quota.trafficPeriodStartedAt);
    });
    queryHtmlAll('[data-quota-expiry]').forEach((element) => {
      element.textContent = formatShanghaiDateTime(quota.trafficExpiresAt);
      element.title = formatQuotaExpiryTitle(quota.trafficExpiresAt);
      element.classList.toggle('danger-text', dateValue(quota.trafficExpiresAt) <= Date.now());
    });
  }

  function renderTrafficTrend() {
    const width = trafficTrendPlot.clientWidth;
    const height = trafficTrendPlot.clientHeight;
    if (width < 120 || height < 90) return;

    trafficTrendChart.setAttribute('viewBox', '0 0 ' + width + ' ' + height);
    trafficTrendChart.setAttribute('width', String(width));
    trafficTrendChart.setAttribute('height', String(height));
    const points = state.trafficTrend.points;
    drawTrendCursor = undefined;
    trafficTrendChart.replaceChildren();
    trafficTrendTooltip.hidden = true;
    const [download, upload] = trendControls.map((button) => button.getAttribute('aria-pressed') === 'true');
    for (const button of trendControls) {
      const selected = button.getAttribute('aria-pressed') === 'true';
      const only = selected && !(download && upload);
      button.setAttribute('aria-disabled', String(only));
      button.title = only
        ? '至少保留一条曲线'
        : (selected ? '隐藏' : '显示') + (button === trendControls[0] ? '下载' : '上传') + '曲线';
    }
    retryTrend.hidden = !state.trafficTrend.error;
    if (state.trafficTrend.error || !points.length) {
      const placeholder =
        state.trafficTrend.error || (state.trafficTrend.cache[state.trafficTrend.range] ? '暂无趋势数据' : '正在加载…');
      trendDown.textContent = trendUp.textContent = '—';
      appendSvgElement(
        trafficTrendChart,
        'text',
        {
          class: 'trend-empty',
          x: '50%',
          y: '50%',
          'text-anchor': 'middle'
        },
        placeholder
      );
      trafficTrendDescription.textContent = placeholder;
      return;
    }

    const maximum = Math.max(
      ...points.map((point) => Math.max(download ? point.downloadBytes : 0, upload ? point.uploadBytes : 0))
    );
    const unit = chartUnit(maximum);
    const step = unit.label === 'B' ? Math.max(1, Math.ceil(maximum / 4)) : chartStep(maximum / unit.value);
    const topLabel = formatAxisNumber(step * 4) + ' ' + unit.label;
    trendMargins.left = Math.max(50, topLabel.length * 8 + 12);
    const { left, right, top, bottom } = trendMargins;
    const plotWidth = width - left - right;
    const baseline = height - bottom;
    /** @param {number} index */
    const xAt = (index) => left + (points.length === 1 ? plotWidth / 2 : (index / (points.length - 1)) * plotWidth);
    /** @param {number} value */
    const yAt = (value) => baseline - (value / (4 * step * unit.value)) * (baseline - top);
    const grid = appendSvgElement(trafficTrendChart, 'g', { class: 'trend-grid' });
    for (let index = 0; index <= (maximum ? 4 : 0); index += 1) {
      const y = yAt(step * index * unit.value);
      appendSvgElement(grid, 'line', { x1: left, y1: y, x2: width - right, y2: y });
      appendSvgElement(
        grid,
        'text',
        { x: left - 9, y: y + 4, 'text-anchor': 'end' },
        index === 4 ? topLabel : formatAxisNumber(step * index)
      );
    }

    const areas = appendSvgElement(trafficTrendChart, 'g', { class: 'trend-areas' });
    /** @param {'download'|'upload'} name @param {'downloadBytes'|'uploadBytes'} field */
    function drawSeries(name, field) {
      const path = trendPath(
        points.map((point) => yAt(point[field])),
        xAt
      );
      const area = path + ' L' + xAt(points.length - 1) + ' ' + baseline + ' L' + xAt(0) + ' ' + baseline + ' Z';
      appendSvgElement(areas, 'path', { class: name, d: area });
      appendSvgElement(trafficTrendChart, 'path', { class: 'trend-line ' + name, d: path });
    }
    if (download && maximum) drawSeries('download', 'downloadBytes');
    if (upload && maximum) drawSeries('upload', 'uploadBytes');
    if (!maximum) {
      appendSvgElement(
        trafficTrendChart,
        'text',
        { x: left + plotWidth / 2, y: (top + baseline) / 2 - 7, 'text-anchor': 'middle' },
        download && upload ? '该时段无流量' : download ? '该时段无下载流量' : '该时段无上传流量'
      );
    }
    const labelIndexes = trendLabelIndexes(points.length, plotWidth);
    const xAxis = appendSvgElement(trafficTrendChart, 'g', { class: 'trend-axis-x' });
    labelIndexes.forEach((index) => {
      const anchor =
        points.length === 1 ? 'middle' : index === 0 ? 'start' : index === points.length - 1 ? 'end' : 'middle';
      appendSvgElement(
        xAxis,
        'text',
        {
          x: xAt(index),
          y: height - 5,
          'text-anchor': anchor
        },
        points[index].label
      );
    });

    const cursor = appendSvgElement(trafficTrendChart, 'g', { class: 'trend-cursor' });
    drawTrendCursor = (index) => {
      cursor.replaceChildren();
      const active = points[index];
      if (!active && !maximum) {
        trafficTrendTooltip.hidden = true;
        return;
      }
      const point = active || points[points.length - 1];
      const x = xAt(active ? index : points.length - 1);
      if (active) appendSvgElement(cursor, 'line', { x1: x, y1: top, x2: x, y2: baseline });
      const r = active || points.length === 1 ? 4.5 : 3.5;
      const overlap = upload && download && Math.abs(yAt(point.downloadBytes) - yAt(point.uploadBytes)) < r;
      if (download)
        appendSvgElement(cursor, 'circle', {
          class: 'trend-point download',
          cx: x,
          cy: yAt(point.downloadBytes),
          r: overlap ? r + 2 : r
        });
      if (upload)
        appendSvgElement(cursor, 'circle', {
          class: 'trend-point upload',
          cx: x,
          cy: yAt(point.uploadBytes),
          r: overlap ? r - 1 : r
        });
      updateTrendTooltip(index, x, width);
    };
    drawTrendCursor(state.trafficTrend.activeIndex);

    const uploadTotal = points.reduce((sum, point) => sum + point.uploadBytes, 0);
    const downloadTotal = points.reduce((sum, point) => sum + point.downloadBytes, 0);
    trendDown.textContent = formatBytes(downloadTotal);
    trendUp.textContent = formatBytes(uploadTotal);
    const rangeLabel =
      state.trafficTrend.range === 'hour' ? '分时' : state.trafficTrend.range === 'month' ? '月' : '日';
    trafficTrendDescription.textContent =
      rangeLabel +
      '趋势，共 ' +
      points.length +
      ' 个时间点，上传 ' +
      formatBytes(uploadTotal) +
      '，下载 ' +
      formatBytes(downloadTotal);
  }

  /**
   * @param {number} activeIndex
   * @param {number} x
   * @param {number} width
   */
  function updateTrendTooltip(activeIndex, x, width) {
    if (activeIndex < 0 || !state.trafficTrend.points[activeIndex]) {
      trafficTrendTooltip.hidden = true;
      return;
    }
    const point = state.trafficTrend.points[activeIndex];
    trafficTrendTooltip.replaceChildren();
    trafficTrendTooltip.appendChild(createTextElement('strong', '', point.label));
    const upload = createTextElement('span', '', '上传 ' + formatBytes(point.uploadBytes));
    upload.prepend(createTextElement('i', 'upload'));
    const download = createTextElement('span', '', '下载 ' + formatBytes(point.downloadBytes));
    download.prepend(createTextElement('i', 'download'));
    trafficTrendTooltip.append(download, upload);
    trafficTrendTooltip.hidden = false;
    const size = trafficTrendTooltip.offsetWidth;
    const offset = x + 14 + size <= width ? x + 14 : x - 14 - size;
    trafficTrendTooltip.style.left = Math.max(0, offset) + 'px';
  }

  function clearTrendCursor() {
    if (state.trafficTrend.activeIndex < 0) return;
    state.trafficTrend.activeIndex = -1;
    drawTrendCursor?.(-1);
  }

  /** @param {PointerEvent} event */
  function updateTrendPointer(event) {
    const points = state.trafficTrend.points;
    if (!points.length) return;
    const rect = trafficTrendPlot.getBoundingClientRect();
    const { left, right } = trendMargins;
    const plotWidth = Math.max(1, rect.width - left - right);
    const ratio = Math.max(0, Math.min(1, (event.clientX - rect.left - left) / plotWidth));
    const index = points.length === 1 ? 0 : Math.round(ratio * (points.length - 1));
    if (index === state.trafficTrend.activeIndex) return;
    state.trafficTrend.activeIndex = index;
    drawTrendCursor?.(index);
  }

  /** @param {KeyboardEvent} event */
  function moveTrendKeyboardCursor(event) {
    if (event.key === 'Escape') return clearTrendCursor();
    if (event.key !== 'ArrowLeft' && event.key !== 'ArrowRight' && event.key !== 'Home' && event.key !== 'End') return;
    const lastIndex = state.trafficTrend.points.length - 1;
    if (lastIndex < 0) return;
    event.preventDefault();
    if (event.key === 'Home') state.trafficTrend.activeIndex = 0;
    else if (event.key === 'End') state.trafficTrend.activeIndex = lastIndex;
    else if (event.key === 'ArrowLeft')
      state.trafficTrend.activeIndex = Math.max(
        0,
        state.trafficTrend.activeIndex < 0 ? lastIndex : state.trafficTrend.activeIndex - 1
      );
    else
      state.trafficTrend.activeIndex = Math.min(
        lastIndex,
        state.trafficTrend.activeIndex < 0 ? 0 : state.trafficTrend.activeIndex + 1
      );
    drawTrendCursor?.(state.trafficTrend.activeIndex);
  }

  /** @param {number} maximum */
  function chartStep(maximum) {
    const rawStep = (maximum * 1.06) / 4;
    const magnitude = Math.pow(10, Math.floor(Math.log10(rawStep)));
    const fraction = rawStep / magnitude;
    const fractions = [1, 1.25, 1.5, 2, 2.5, 3, 4, 5, 6, 8, 10];
    const niceFraction = fractions.find((candidate) => candidate >= fraction) || 10;
    return niceFraction * magnitude;
  }

  /** @param {number} maximum */
  function chartUnit(maximum) {
    if (maximum >= GIB * 1024) return { value: GIB * 1024, label: 'TB' };
    if (maximum >= GIB) return { value: GIB, label: 'GB' };
    if (maximum >= 1048576) return { value: 1048576, label: 'MB' };
    if (maximum >= 1024) return { value: 1024, label: 'KB' };
    return { value: 1, label: 'B' };
  }

  /** @param {number} value */
  function formatAxisNumber(value) {
    if (value === 0) return '0';
    if (Math.abs(value) >= 100) return String(Math.round(value));
    if (Math.abs(value) >= 10) return value.toFixed(1).replace(/\.0$/, '');
    return value.toFixed(2).replace(/0+$/, '').replace(/\.$/, '');
  }

  /** @param {number[]} heights @param {(index: number) => number} xAt */
  function trendPath(heights, xAt) {
    // Equally spaced monotone Hermite segments keep extrema at the measured samples.
    const slopes = heights.map((y, i) => {
      const before = y - heights[i - 1];
      const after = heights[i + 1] - y;
      if (!i) return after || 0;
      if (i === heights.length - 1) return before;
      return before * after > 0 ? (2 * before * after) / (before + after) : 0;
    });
    let path = 'M' + xAt(0) + ' ' + heights[0];
    for (let i = 1; i < heights.length; i++) {
      const a = heights[i - 1] + slopes[i - 1] / 3;
      const b = heights[i] - slopes[i] / 3;
      path += ' C' + [xAt(i - 2 / 3), a, xAt(i - 1 / 3), b, xAt(i), heights[i]].join(' ');
    }
    return path;
  }

  /** @param {number} length @param {number} width */
  function trendLabelIndexes(length, width) {
    if (length <= 1) return [0];
    const segments = Math.min(length - 1, Math.max(1, Math.min(6, Math.floor(width / 78))));
    return Array.from({ length: segments + 1 }, (_, index) => Math.round((index * (length - 1)) / segments));
  }

  function renderTrafficRanking() {
    trafficRankingEl.replaceChildren();
    const users = state.users
      .slice()
      .sort((a, b) => totalBytes(b) - totalBytes(a))
      .slice(0, 5);
    if (!users.length) {
      trafficRankingEl.appendChild(createTextElement('p', 'muted', '暂无用户'));
      return;
    }
    const maximum = Math.max(1, totalBytes(users[0]));
    users.forEach((user, index) => {
      const row = document.createElement('div');
      row.className = 'ranking-row';
      const button = createButtonElement('user-link', user.name || '未命名');
      button.addEventListener('click', () => openUserFromAnywhere(user));
      row.append(
        createTextElement('span', 'rank-index', String(index + 1)),
        button,
        createBarTrack((totalBytes(user) / maximum) * 100),
        createTextElement('span', 'rank-value', formatBytes(totalBytes(user)))
      );
      trafficRankingEl.appendChild(row);
    });
  }

  function renderRecentUsers() {
    recentUsersBody.closest('table')?.deleteCaption();
    recentUsersBody.replaceChildren();
    const users = state.users
      .slice()
      .sort((a, b) => dateValue(b.lastSeenAt) - dateValue(a.lastSeenAt))
      .slice(0, 9);
    if (!users.length) {
      showEmptyTable(recentUsersBody, '暂无用户');
      return;
    }
    users.forEach((user) => {
      const row = document.createElement('tr');
      const anomalyCount = nonNegativeNumber(user.anomalies);
      const nameCell = appendTableCell(row);
      const button = createButtonElement('user-link', user.name || '未命名');
      button.addEventListener('click', () => openUserFromAnywhere(user));
      nameCell.appendChild(button);
      appendTableCell(row, nonNegativeNumber(user.devices), 'num recent-devices');
      appendTableCell(row, formatCompactBytes(user.uploadBytes), 'num');
      appendTableCell(row, formatCompactBytes(user.downloadBytes), 'num');
      appendTableCell(row, formatCompactBytes(totalBytes(user)), 'num recent-total');
      appendTableCell(row, anomalyCount, 'num ' + (anomalyCount > 0 ? 'danger-text' : 'muted'));
      appendTableCell(row, formatShortTime(user.lastSeenAt), 'recent-seen', formatTime(user.lastSeenAt));
      recentUsersBody.appendChild(row);
    });
  }

  function renderRecentAnomalies() {
    recentAnomaliesBody.closest('table')?.deleteCaption();
    recentAnomaliesBody.replaceChildren();
    const rows = state.anomalies.slice(0, 3);
    if (!rows.length) {
      showEmptyTable(recentAnomaliesBody, '暂无异常记录');
      return;
    }
    rows.forEach((entry) => {
      const row = document.createElement('tr');
      const user = state.users.find((item) => item.id === entry.userId);
      const link = createButtonElement('user-link', entry.userName || entry.userId || '-');
      link.disabled = !user;
      if (user) link.addEventListener('click', () => openUserFromAnywhere(user, entry));
      appendTableCell(row).appendChild(link);
      appendTableCell(row, entry.deviceName || entry.deviceId || '-');
      appendTableCell(
        row,
        formatBytes(nonNegativeNumber(entry.uploadBytes) + nonNegativeNumber(entry.downloadBytes)),
        'num danger-text'
      );
      const time = formatTime(entry.createdAt);
      const timeCell = appendTableCell(row, undefined, '', time);
      if (time === '—') timeCell.textContent = time;
      else
        timeCell.append(
          createTextElement('span', 'visually-hidden', time.slice(0, 5)),
          time.slice(5, -3),
          createTextElement('span', 'visually-hidden', time.slice(-3))
        );
      recentAnomaliesBody.appendChild(row);
    });
  }

  function resetUserPageAndRender() {
    state.userPage = 1;
    renderUsers();
  }

  function getFilteredSortedUsers() {
    const search = userSearch.value.trim().toLocaleLowerCase('zh-CN');
    const subscription = userSubscriptionFilter.value;
    const anomaly = userAnomalyFilter.value;
    return state.users
      .filter((user) => {
        const haystack = [user.name, formatAppVersion(user.latestAppVersion)].join(' ');
        if (search && !haystack.toLocaleLowerCase('zh-CN').includes(search)) return false;
        if (subscription && subscriptionLabel(user) !== subscription) return false;
        const count = nonNegativeNumber(user.anomalies);
        if (anomaly === 'has' && count <= 0) return false;
        if (anomaly === 'none' && count > 0) return false;
        return true;
      })
      .sort((a, b) => {
        const result = compareUserValue(a, b, state.userSort.key);
        return state.userSort.direction === 'asc' ? result : -result;
      });
  }

  function renderUsers() {
    const filtered = getFilteredSortedUsers();
    const totalPages = Math.max(1, Math.ceil(filtered.length / state.userPageSize));
    state.userPage = Math.min(state.userPage, totalPages);
    const start = (state.userPage - 1) * state.userPageSize;
    const visible = filtered.slice(start, start + state.userPageSize);
    usersBody.closest('table')?.deleteCaption();
    usersBody.replaceChildren();
    updateUserSortHeaders();
    pruneUserSelection();
    if (!visible.length) {
      showEmptyTable(
        usersBody,
        state.users.length ? '没有匹配的用户，请更改筛选条件' : '暂无用户，客户端启用云服务后会显示在这里'
      );
    } else {
      visible.forEach((user) => {
        const row = document.createElement('tr');
        const userId = user.id || '';
        const displayName = user.name || '未命名';
        const logicalDevices = nonNegativeNumber(user.devices);
        const deviceRecords = nonNegativeNumber(user.deviceRecords);
        row.dataset.userId = userId;
        row.tabIndex = -1;
        row.setAttribute('aria-label', displayName + '，查看详情');
        if (userId && userId === state.activeUserId) row.classList.add('is-active');
        const selectCell = appendTableCell(row, undefined, 'select-cell');
        const checkbox = document.createElement('input');
        checkbox.type = 'checkbox';
        checkbox.setAttribute('aria-label', '选择' + displayName);
        checkbox.checked = Boolean(userId) && state.selectedUserIds.has(userId);
        checkbox.addEventListener('click', (event) => event.stopPropagation());
        checkbox.addEventListener('change', (event) => {
          event.stopPropagation();
          if (!userId) return;
          if (checkbox.checked) state.selectedUserIds.add(userId);
          else state.selectedUserIds.delete(userId);
          updateUserSelectionUi(visible, filtered);
        });
        selectCell.appendChild(checkbox);
        appendTableCell(row, displayName, 'name-cell', displayName);
        appendTableCell(row).appendChild(createSubscriptionBadge(subscriptionLabel(user)));
        appendTableCell(
          row,
          formatAppVersion(user.latestAppVersion),
          'client-version',
          user.appVersionReportedAt
            ? '最近版本上报：' + formatTime(user.appVersionReportedAt)
            : '尚未收到客户端版本上报'
        );
        appendTableCell(row, formatNoticeStatus(user), 'notice-status');
        appendTableCell(row, logicalDevices, 'num', '去重设备 ' + logicalDevices + '，设备记录 ' + deviceRecords);
        appendTableCell(row, formatBytes(nonNegativeNumber(user.uploadBytes)), 'num');
        appendTableCell(row, formatBytes(nonNegativeNumber(user.downloadBytes)), 'num');
        appendTableCell(row, formatBytes(totalBytes(user)), 'num');
        appendTableCell(
          row,
          nonNegativeNumber(user.anomalies),
          'num ' + (nonNegativeNumber(user.anomalies) ? 'danger-text' : 'success-text')
        );
        appendTableCell(row, formatTime(user.lastSeenAt));
        const actionCell = appendTableCell(row);
        const detailButton = createButtonElement('button secondary small', '详情');
        actionCell.appendChild(detailButton);
        const open = () => {
          const load = () => runAction(null, displayName + ' 加载中', () => loadUserOverview(userId, displayName));
          if (state.activeUserId === userId) load();
          else leaveUser(load);
        };
        row.addEventListener('click', (event) => {
          if (event.target instanceof Element && !event.target.closest('button,.select-cell')) {
            detailButton.focus();
            open();
          }
        });
        detailButton.setAttribute('aria-label', '查看' + displayName + '的详情');
        detailButton.addEventListener('click', (event) => {
          event.stopPropagation();
          open();
        });
        usersBody.appendChild(row);
      });
    }
    clearUserFilters.hidden = !(userSearch.value || userSubscriptionFilter.value || userAnomalyFilter.value);
    userCountEl.textContent = (clearUserFilters.hidden ? '' : filtered.length + ' / ') + state.users.length + ' 个用户';
    userPageSummary.textContent =
      filtered.length + ' 条' + (filtered.length ? '，' + state.userPage + '/' + totalPages + ' 页' : '');
    renderPagination(userPagination, state.userPage, totalPages, (page) => {
      state.userPage = page;
      renderUsers();
    });
    revealSelectedUser(state.activeUserId);
    updateUserSelectionUi(visible, filtered);
  }

  function updateUserSortHeaders() {
    queryButtonAll('[data-user-sort]').forEach((button) => {
      const active = button.dataset.userSort === state.userSort.key;
      const mark = button.querySelector('.sort-mark');
      if (mark) mark.textContent = active ? (state.userSort.direction === 'asc' ? '↑' : '↓') : '↕';
      const header = button.closest('th');
      if (header) {
        header.setAttribute(
          'aria-sort',
          active ? (state.userSort.direction === 'asc' ? 'ascending' : 'descending') : 'none'
        );
      }
    });
  }

  /**
   * @param {string} userId
   * @param {string} name
   * @param {boolean} [refresh]
   * @param {AnomalyRecord} [anomaly]
   */
  async function loadUserOverview(userId, name, refresh = false, anomaly) {
    if (!userId) return;
    if (!refresh && state.activeUserId === userId && userDrawer.classList.contains('is-open')) {
      await refreshActiveUserNotice(true);
      setStatus('');
      return;
    }
    if (state.activeUserId && state.activeUserId !== userId) {
      drawerReturnFocus = null;
      closeUserContext();
    }
    if (
      !userDrawer.classList.contains('is-open') &&
      document.activeElement instanceof HTMLElement &&
      !userDrawer.contains(document.activeElement)
    ) {
      drawerReturnFocus = document.activeElement;
    }
    const session = sessionSequence;
    const sequence = ++state.userLoadSequence;
    const edits = editRevision;
    detailRequests?.abort();
    const controller = new AbortController();
    detailRequests = controller;
    const { signal } = controller;
    const base = '/api/admin/users/' + encodeURIComponent(userId);
    const responses = await Promise.all([
      api(base + '/config', { signal }),
      /** @type {Promise<TrafficRow[]>} */ (loadPagedCollection(base + '/traffic', 'rows', undefined, signal)),
      api(base + '/profile', { signal }),
      api(base + '/notice', { signal })
    ])
      .catch((error) => {
        if (signal.aborted) return;
        controller.abort();
        throw error;
      })
      .finally(() => {
        if (detailRequests === controller) detailRequests = undefined;
      });
    if (!responses || signal.aborted || session !== sessionSequence || sequence !== state.userLoadSequence) return;
    if (refresh && edits !== editRevision) {
      setStatus('已保留编辑内容，请稍后刷新');
      return;
    }
    const [configResponse, trafficRows, profileResponse, noticeResponse] = responses;
    const user = state.users.find((entry) => entry.id === userId) || { id: userId, name: name };
    state.activeUserId = userId;
    state.activeUserName = name;
    state.activeUserTrafficRows = Array.isArray(trafficRows) ? trafficRows : [];
    if (!refresh) {
      inspectedAnomaly = anomaly;
      state.userTrafficPage = 1;
    }
    if (inspectedAnomaly) {
      const index = state.activeUserTrafficRows.findIndex(matchesAnomaly);
      if (index >= 0 && !refresh) state.userTrafficPage = Math.floor(index / state.userTrafficPageSize) + 1;
      trafficMatch.textContent =
        (inspectedAnomaly.date || '') +
        '  ' +
        (inspectedAnomaly.deviceName || inspectedAnomaly.deviceId || '') +
        '，单次上报 ' +
        formatBytes(
          nonNegativeNumber(inspectedAnomaly.uploadBytes) + nonNegativeNumber(inspectedAnomaly.downloadBytes)
        ) +
        (index < 0 ? '，未找到对应的每日记录' : '，下表为当日合计');
    }
    trafficMatch.hidden = !inspectedAnomaly;
    renderUserProfile(user);
    renderUserConfig(configResponse);
    renderUserTraffic(state.activeUserTrafficRows);
    const profileUser = /** @type {UserRecord} */ (asRecord(profileResponse.user) || user);
    renderUserManagement(profileUser, /** @type {UserNoticeResponse} */ (noticeResponse));

    drawerContent.hidden = false;
    if (!refresh) setDrawerTab(anomaly ? 'traffic' : 'config');
    populateMergeTargets();
    resetMergePreview();
    revealSelectedUser(userId);
    openDrawerOverlay();
    setStatus('');
  }

  /** @param {UserRecord} user */
  function renderUserProfile(user) {
    const name = user.name || '未命名';
    activeUserInitialEl.textContent = Array.from(name)[0] || '—';
    activeUserNameEl.title = activeUserNameEl.textContent = name;
    activeUserVersionEl.textContent = formatAppVersion(user.latestAppVersion);
    activeUserReportedAtEl.textContent = formatShortTime(user.lastSeenAt);
    activeUserDevicesEl.textContent = String(nonNegativeNumber(user.devices));
    activeUserRecordsEl.textContent = String(nonNegativeNumber(user.deviceRecords));
    activeUserTrafficEl.textContent = formatBytes(totalBytes(user));
    activeUserAnomaliesEl.textContent = String(nonNegativeNumber(user.anomalies));
    activeUserAnomaliesEl.classList.toggle('danger-text', nonNegativeNumber(user.anomalies) > 0);
  }

  /** @param {string} name */
  function setDrawerTab(name) {
    if (name !== 'config') maskLink('user');
    userDrawer.scrollTop = 0;
    queryButtonAll('[data-drawer-tab]').forEach((tab) => {
      const active = tab.dataset.drawerTab === name;
      tab.classList.toggle('is-active', active);
      tab.setAttribute('aria-selected', active ? 'true' : 'false');
      tab.tabIndex = active ? 0 : -1;
    });
    queryHtmlAll('[data-drawer-section]').forEach((section) => {
      section.hidden = section.dataset.drawerSection !== name;
    });
    scheduleViewportLayout();
  }

  function openDrawerOverlay() {
    userDrawer.classList.add('is-open');
    syncDrawerMode();
  }

  function closeDrawerOverlay() {
    if (userDrawer.open && typeof userDrawer.close === 'function') userDrawer.close();
    else userDrawer.removeAttribute('open');
    userDrawer.classList.remove('is-open');
    document.body.append(toast);
  }

  function syncDrawerMode() {
    if (!userDrawer.classList.contains('is-open')) return;
    const modal = state.view !== 'users' || !mediaMatches('(min-width: 1640px)');
    if (userDrawer.open && userDrawer.getAttribute('aria-modal') === String(modal)) return;
    if (userDrawer.open) userDrawer.close();
    userDrawer.setAttribute('aria-modal', String(modal));
    toast.classList.remove('is-visible');
    if (modal) userDrawer.append(toast);
    else document.body.append(toast);
    if (typeof userDrawer.showModal !== 'function') userDrawer.setAttribute('open', '');
    else if (modal) userDrawer.showModal();
    else userDrawer.show();
  }

  function closeUserContext() {
    for (const form of personalForms) {
      delete form.dataset.dirty;
      for (const field of controls(form)) saved.delete(field);
    }
    inspectedAnomaly = undefined;
    userProfileNameEl.value = userNoticeMessage.value = '';
    noticeReceiptList.replaceChildren();
    detailsBody.closest('table')?.deleteCaption();
    detailsBody.replaceChildren();
    mergeTargetEl.value = '';
    resetSubscription('user', {});
    detailRequests?.abort();
    const returnFocus = drawerReturnFocus?.isConnected
      ? drawerReturnFocus
      : queryHtmlAll('#users tr[data-user-id]')
          .find((row) => row.dataset.userId === state.activeUserId)
          ?.querySelector('button');
    state.userLoadSequence += 1;
    state.activeUserId = '';
    state.activeUserName = '';
    state.activeUserTrafficRows = [];
    state.profileRequestId = '';
    state.noticeRequestId = '';
    state.userTrafficPage = 1;
    drawerContent.hidden = true;

    closeDrawerOverlay();
    revealSelectedUser('');
    resetMergePreview();
    drawerReturnFocus = null;
    if (returnFocus && returnFocus.isConnected) {
      const requestFrame =
        typeof window.requestAnimationFrame === 'function'
          ? window.requestAnimationFrame.bind(window)
          : /** @param {FrameRequestCallback} callback */ (callback) => window.setTimeout(callback, 0);
      requestFrame(() => {
        if (!userDrawer.open && !adminWorkspace.hidden) returnFocus.focus();
      });
    }
  }

  /** @param {string} userId */
  function revealSelectedUser(userId) {
    queryHtmlAll('#users tr[data-user-id]').forEach((row) =>
      row.classList.toggle('is-active', Boolean(userId) && row.dataset.userId === userId)
    );
  }

  /** @param {Record<string, unknown>} data */
  function renderUserConfig(data) {
    const override = /** @type {AdminConfig | null} */ (asRecord(data.override));
    const effective = /** @type {AdminConfig} */ (asRecord(data.effective) || {});
    const permissionOverride = data.canEditManagedConfigOverride;
    userCanEditManagedConfigEl.value =
      typeof permissionOverride === 'boolean' ? (permissionOverride ? 'true' : 'false') : 'inherit';
    userCanEditManagedConfigEl.dataset.savedValue = userCanEditManagedConfigEl.value;
    const canEdit = permissionOverride == null ? effective.canEditManagedConfig : undefined;
    const permission = (canEdit ?? saved.get(globalCanEditManagedConfigEl) !== 'false') ? '允许' : '禁止';
    userCanEditManagedConfigEl.options[0].text = '跟随全局（' + permission + '）';
    resetSubscription('user', effective);
    const inherited = !override?.subscriptionUrl && override?.subscriptionReviewSource !== 'user';
    userSubscriptionEl.dataset.inherited = String(inherited);
    subscriptionOrigin.textContent = effective.subscriptionNeedsReview
      ? ''
      : inherited
        ? '当前使用全局设置，选择单独配置可更换地址'
        : '个人地址，清空后改用全局订阅';
    setInheritedChoice(userRuleProfileEl, globalRuleProfileEl, override?.ruleProfile, effective.ruleProfile);
    setInheritedChoice(
      userPreferredRegionEl,
      globalPreferredRegionEl,
      override?.preferredRegion,
      effective.preferredRegion
    );
    setInheritedChoice(
      userRegionFallbackEl,
      globalRegionFallbackEl,
      override?.regionFallback,
      effective.regionFallback
    );
    resetUserConfigButton.disabled = !override;
    setUserMode(getUserModeFromConfig(override));
    capture(personalForm);
    setUserSubscriptionState(effective, override);
  }

  /**
   * @param {UserRecord} profile
   * @param {UserNoticeResponse | null} noticeData
   */
  function renderUserManagement(profile, noticeData) {
    state.profileRequestId = '';
    state.noticeRequestId = '';
    userProfileNameEl.value = profile && profile.name ? String(profile.name) : state.activeUserName;
    capture(profileForm);
    clearFieldError(userProfileNameEl, userProfileNameError);
    renderUserNotice(noticeData ? noticeData.notice || null : null);
    renderNoticeReceipts(noticeData);
  }

  /** @param {UserNoticeSummary | null} notice */
  function renderUserNotice(notice) {
    const exists = Boolean(notice && Number.isSafeInteger(Number(notice.revision)));
    userNoticeTone.value = exists && notice && notice.tone === 'warning' ? 'warning' : 'info';
    userNoticeMessage.value = exists && notice && typeof notice.message === 'string' ? notice.message : '';
    userNoticeDuration.value = String(getNoticeDurationForEditor(notice, exists));
    capture(noticeForm);
    clearFieldError(userNoticeMessage, userNoticeError);
    userNoticeDuration.removeAttribute('aria-invalid');
  }

  /**
   * @param {UserNoticeSummary | null} notice
   * @param {boolean} exists
   * @returns {number}
   */
  function getNoticeDurationForEditor(notice, exists) {
    if (!exists || !notice || notice.enabled === false) return USER_NOTICE_DEFAULT_DURATION_MINUTES;
    const remaining = dateValue(notice.expiresAt) - Date.now();
    if (!Number.isFinite(remaining) || remaining <= 0) return USER_NOTICE_DEFAULT_DURATION_MINUTES;
    const rounded =
      Math.ceil(remaining / (USER_NOTICE_DURATION_STEP_MINUTES * 60000)) * USER_NOTICE_DURATION_STEP_MINUTES;
    return Math.min(USER_NOTICE_MAX_DURATION_MINUTES, Math.max(USER_NOTICE_MIN_DURATION_MINUTES, rounded));
  }

  /** @param {number} delta */
  function adjustUserNoticeDuration(delta) {
    markEdit();
    const current = parseUserNoticeDuration(userNoticeDuration.value);
    const base = current === null ? USER_NOTICE_DEFAULT_DURATION_MINUTES : current;
    const next = Math.min(USER_NOTICE_MAX_DURATION_MINUTES, Math.max(USER_NOTICE_MIN_DURATION_MINUTES, base + delta));
    userNoticeDuration.value = String(next);
    updateDraft(noticeForm);
    clearFieldError(userNoticeDuration, userNoticeError);
    state.noticeRequestId = '';
  }

  /** @param {UserNoticeResponse | null} data */
  function renderNoticeReceipts(data) {
    const notice = data?.notice;
    const active = notice?.enabled && dateValue(notice.expiresAt) > Date.now();
    noticeState.textContent = !notice
      ? '暂无通知'
      : !notice.enabled
        ? '已停发'
        : active
          ? formatShortTime(notice.expiresAt) + ' 到期'
          : '已过期';
    clearUserNoticeButton.hidden = !active;
    clearUserNoticeButton.disabled = !active;
    const acknowledgements = data && Array.isArray(data.acknowledgements) ? data.acknowledgements : [];
    const acknowledgedCount = Number(data && data.acknowledgedCount);
    const deviceCount = Number(data && data.deviceCount);
    noticeReceiptSummary.textContent =
      (Number.isFinite(acknowledgedCount)
        ? acknowledgedCount
        : acknowledgements.filter((entry) => entry.acknowledgedAt).length) +
      '/' +
      (Number.isFinite(deviceCount) ? deviceCount : acknowledgements.length);
    noticeReceiptList.replaceChildren();
    acknowledgements.forEach((entry) => {
      const item = document.createElement('li');
      item.appendChild(createTextElement('span', 'receipt-name', entry.deviceName || '未命名设备'));
      item.appendChild(
        createTextElement(
          'span',
          'receipt-state',
          entry.acknowledgedAt ? formatShortTime(entry.acknowledgedAt) : '未读'
        )
      );
      noticeReceiptList.appendChild(item);
    });
  }

  /** @param {UserRecord} user */
  function formatNoticeStatus(user) {
    const notice = user && user.notice;
    if (!notice || notice.enabled === false) return '—';
    const expires = dateValue(notice.expiresAt);
    if (!Number.isFinite(expires) || expires <= Date.now()) return '—';
    if (notice.acknowledgedCount == null) return '—';
    return (nonNegativeNumber(notice.acknowledgedCount) || 0) + '/' + (nonNegativeNumber(notice.deviceCount) || 0);
  }

  function pruneUserSelection() {
    const known = new Set(
      state.users.map((user) => user.id).filter(/** @returns {id is string} */ (id) => Boolean(id))
    );
    Array.from(state.selectedUserIds).forEach((userId) => {
      if (!known.has(userId)) state.selectedUserIds.delete(userId);
    });
  }

  /** @returns {string[]} */
  function getSelectedUserIds() {
    return state.users
      .filter((user) => Boolean(user.id) && state.selectedUserIds.has(user.id || ''))
      .map((user) => user.id || '');
  }

  /** @param {boolean} selected */
  function toggleVisibleUserSelection(selected) {
    getFilteredSortedUsers()
      .slice((state.userPage - 1) * state.userPageSize, state.userPage * state.userPageSize)
      .forEach((user) => {
        if (!user.id) return;
        if (selected) state.selectedUserIds.add(user.id);
        else state.selectedUserIds.delete(user.id);
      });
    renderUsers();
  }

  function selectAllFilteredUsers() {
    getFilteredSortedUsers().forEach((user) => {
      if (user.id) state.selectedUserIds.add(user.id);
    });
    renderUsers();
  }

  /** @param {UserRecord[]} visible @param {UserRecord[]} filtered */
  function updateUserSelectionUi(visible, filtered) {
    const selectedCount = state.selectedUserIds.size;
    const outside = selectedCount - filtered.filter((user) => state.selectedUserIds.has(user.id || '')).length;
    const limitExceeded = selectedCount > USER_NOTICE_BROADCAST_MAX_USERS;
    selectFilteredUsers.disabled = !filtered.length;
    selectVisibleUsers.disabled = !visible.length;
    userSelectionCount.textContent =
      '已选 ' +
      selectedCount +
      ' 人' +
      (outside ? '，筛选外 ' + outside + ' 人' : '') +
      (limitExceeded ? '，每批最多 ' + USER_NOTICE_BROADCAST_MAX_USERS + ' 人' : '');
    userSelectionCount.classList.toggle('danger-text', limitExceeded || outside > 0);
    clearSelection.disabled = selectedCount === 0;
    broadcastNoticeButton.disabled = selectedCount === 0 || limitExceeded;
    resetSelectedNoticesButton.disabled = selectedCount === 0 || limitExceeded;
    clearSelection.hidden = broadcastNoticeButton.hidden = resetSelectedNoticesButton.hidden = !selectedCount;
    userSelectionCount.hidden = !selectedCount;
    const visibleIds = visible.filter((user) => Boolean(user.id));
    const selectedVisible = visibleIds.filter((user) => state.selectedUserIds.has(user.id || '')).length;
    selectVisibleUsers.checked = visibleIds.length > 0 && selectedVisible === visibleIds.length;
    selectVisibleUsers.indeterminate = selectedVisible > 0 && selectedVisible < visibleIds.length;
  }

  /** @param {string[]} userIds */
  function selectionSummary(userIds) {
    const filtered = new Set(getFilteredSortedUsers().map((user) => user.id));
    const outside = userIds.filter((id) => !filtered.has(id)).length;
    return userIds.length + ' 人' + (outside ? '，包含筛选外的 ' + outside + ' 人' : '');
  }

  function openBroadcastDialog() {
    const userIds = getSelectedUserIds();
    if (!userIds.length || userIds.length > USER_NOTICE_BROADCAST_MAX_USERS) return;
    state.broadcastUserIds = userIds;
    const recipients = state.users.filter((user) => state.selectedUserIds.has(user.id || ''));
    const active = recipients.filter(
      (user) => user.notice?.enabled && dateValue(user.notice.expiresAt) > Date.now()
    ).length;
    broadcastTargetSummary.textContent =
      '发给 ' +
      selectionSummary(userIds) +
      (active ? '。将替换其中 ' + active + ' 人的当前通知，并重新统计已读。' : '');
    broadcastNames.textContent = recipients.map((user) => user.name || '未命名').join('、');
    broadcastNoticeTone.value = 'info';
    broadcastNoticeDuration.value = String(USER_NOTICE_DEFAULT_DURATION_MINUTES);
    broadcastNoticeMessage.value = '';
    clearFieldError(broadcastNoticeMessage, broadcastNoticeError);
    broadcastNoticeDuration.removeAttribute('aria-invalid');
    setBroadcastRetry(false);
    if (typeof broadcastDialog.showModal === 'function') broadcastDialog.showModal();
    else broadcastDialog.setAttribute('open', '');
  }

  /** @param {boolean} retry */
  function setBroadcastRetry(retry) {
    if (!retry) state.broadcastRequestId = '';
    broadcastNoticeMessage.readOnly = retry;
    broadcastNoticeDuration.readOnly = retry;
    broadcastNoticeTone.disabled = retry;
    for (const button of queryButtonAll('#broadcastDialog .stepper-button')) button.disabled = retry;
    confirmBroadcastNoticeButton.textContent = retry ? '重试' : '发送';
  }

  function closeBroadcastDialog() {
    if (typeof broadcastDialog.close === 'function' && broadcastDialog.open) broadcastDialog.close();
    else broadcastDialog.removeAttribute('open');
  }

  /** @param {number} delta */
  function adjustBroadcastNoticeDuration(delta) {
    const current = parseUserNoticeDuration(broadcastNoticeDuration.value);
    const base = current === null ? USER_NOTICE_DEFAULT_DURATION_MINUTES : current;
    const next = Math.min(USER_NOTICE_MAX_DURATION_MINUTES, Math.max(USER_NOTICE_MIN_DURATION_MINUTES, base + delta));
    broadcastNoticeDuration.value = String(next);
    clearFieldError(broadcastNoticeDuration, broadcastNoticeError);
  }

  async function submitBroadcastNotice() {
    const session = sessionSequence;
    const userIds = state.broadcastUserIds;
    if (!userIds.length || userIds.length > USER_NOTICE_BROADCAST_MAX_USERS) return;
    const message = broadcastNoticeMessage.value.trim();
    const durationMinutes = parseUserNoticeDuration(broadcastNoticeDuration.value);
    clearFieldError(broadcastNoticeMessage, broadcastNoticeError);
    broadcastNoticeDuration.removeAttribute('aria-invalid');
    if (!message || Array.from(message).length > 500 || hasControlCharacters(message)) {
      setFieldError(broadcastNoticeMessage, broadcastNoticeError, '请输入 1 至 500 个有效字符');
      return;
    }
    if (durationMinutes === null) {
      setFieldError(broadcastNoticeDuration, broadcastNoticeError, '持续时间请使用 5 分钟的整数倍（5 分钟至 7 天）');
      return;
    }
    const requestId = state.broadcastRequestId || createRequestId();
    state.broadcastRequestId = requestId;
    setBroadcastRetry(true);
    const data = await api('/api/admin/notices/broadcast', {
      method: 'POST',
      headers: { 'content-type': 'application/json' },
      body: JSON.stringify({
        userIds: userIds,
        message: message,
        tone: broadcastNoticeTone.value === 'warning' ? 'warning' : 'info',
        durationMinutes: durationMinutes,
        requestId: requestId
      })
    });
    if (session !== sessionSequence) return;
    const failedCount = Array.isArray(data.failed) ? data.failed.length : 0;
    const result = formatNoticeBatchResult('发送', data);
    if (failedCount) {
      broadcastNoticeError.textContent = result + '。重试时已成功的用户不会重复发送。';
    } else {
      closeBroadcastDialog();
      batchResult.hidden = false;
      batchResult.textContent = result;
    }
    await loadUsers();
    if (session !== sessionSequence) return;
    renderUsers();
    if (state.activeUserId && userIds.includes(state.activeUserId)) {
      await refreshActiveUserNotice(hasDraft(noticeForm));
      if (session !== sessionSequence) return;
    }
    setStatus(result);
    showToast(result);
  }

  async function resetSelectedNotices() {
    const session = sessionSequence;
    const userIds = getSelectedUserIds();
    if (!userIds.length || userIds.length > USER_NOTICE_BROADCAST_MAX_USERS) return;
    const accepted = await askConfirm('停止发送通知？已选 ' + selectionSummary(userIds), '停止');
    if (session !== sessionSequence || !accepted) return;
    const userKey = userIds.slice().sort().join(',');
    if (state.resetNoticesUserKey !== userKey) {
      state.resetNoticesRequestId = '';
      state.resetNoticesUserKey = userKey;
    }
    const requestId = state.resetNoticesRequestId || createRequestId();
    state.resetNoticesRequestId = requestId;
    const data = await api('/api/admin/notices/reset', {
      method: 'POST',
      headers: { 'content-type': 'application/json' },
      body: JSON.stringify({ userIds: userIds, requestId: requestId })
    });
    if (session !== sessionSequence) return;
    const failedCount = Array.isArray(data.failed) ? data.failed.length : 0;
    if (!failedCount) {
      state.resetNoticesRequestId = '';
      state.resetNoticesUserKey = '';
    }
    await loadUsers();
    if (session !== sessionSequence) return;
    renderUsers();
    if (state.activeUserId && userIds.includes(state.activeUserId)) {
      await refreshActiveUserNotice(hasDraft(noticeForm));
      if (session !== sessionSequence) return;
    }
    const result = formatNoticeBatchResult('停止', data);
    batchResult.hidden = false;
    batchResult.textContent = result;
    setStatus(result);
    showToast(result);
  }

  /**
   * @param {string} action
   * @param {Record<string, unknown>} data
   */
  function formatNoticeBatchResult(action, data) {
    const sent = Math.max(0, Number(data.sent) || 0);
    const alreadyApplied = Math.max(0, Number(data.alreadyApplied) || 0);
    const failed = Array.isArray(data.failed) ? data.failed.length : 0;
    const successful = sent + alreadyApplied;
    const names = Array.isArray(data.failed)
      ? data.failed.map((item) => state.users.find((user) => user.id === item.userId)?.name || item.userId)
      : [];
    return (
      action + '成功 ' + successful + ' 人' + (failed ? '，失败 ' + failed + ' 人（' + names.join('、') + '）' : '')
    );
  }

  async function refreshActiveUserNotice(receiptsOnly = false) {
    if (!state.activeUserId) return;
    const session = sessionSequence;
    const userId = state.activeUserId;
    const sequence = state.userLoadSequence;
    const revision = ++noticeRefresh;
    const noticeData = /** @type {UserNoticeResponse | undefined} */ (
      await api('/api/admin/users/' + encodeURIComponent(userId) + '/notice').catch((error) => {
        if (revision !== noticeRefresh || session !== sessionSequence || !isCurrentUserContext(userId, sequence))
          return;
        throw error;
      })
    );
    if (
      !noticeData ||
      revision !== noticeRefresh ||
      session !== sessionSequence ||
      !isCurrentUserContext(userId, sequence)
    )
      return;
    if (!receiptsOnly && !hasDraft(noticeForm)) renderUserNotice(noticeData.notice || null);
    applyNoticeReceipts(noticeData);
  }

  /** @param {UserNoticeResponse} noticeData */
  function applyNoticeReceipts(noticeData) {
    const userId = state.activeUserId;
    const user = state.users.find((user) => user.id === userId);
    if (user) {
      user.notice = noticeData.notice
        ? { ...noticeData.notice, acknowledgedCount: noticeData.acknowledgedCount, deviceCount: noticeData.deviceCount }
        : null;
      const row = queryHtmlAll('#users tr[data-user-id]').find((row) => row.dataset.userId === userId);
      const status = row?.querySelector('.notice-status');
      if (status) status.textContent = formatNoticeStatus(user);
    }
    renderNoticeReceipts(noticeData);
  }

  /** @param {TrafficRow[]} rows */
  function renderUserTraffic(rows) {
    state.activeUserTrafficRows = Array.isArray(rows) ? rows : [];
    renderUserTrafficPage();
  }

  function renderUserTrafficPage() {
    detailsBody.closest('table')?.deleteCaption();
    detailsBody.replaceChildren();
    const rows = state.activeUserTrafficRows;
    const totalPages = Math.max(1, Math.ceil(rows.length / state.userTrafficPageSize));
    state.userTrafficPage = Math.min(state.userTrafficPage, totalPages);
    const start = (state.userTrafficPage - 1) * state.userTrafficPageSize;
    const visibleRows = rows.slice(start, start + state.userTrafficPageSize);
    trafficPageSummary.textContent =
      rows.length + ' 条' + (rows.length ? '，' + state.userTrafficPage + '/' + totalPages + ' 页' : '');
    renderPagination(trafficPagination, state.userTrafficPage, totalPages, (page) => {
      state.userTrafficPage = page;
      renderUserTrafficPage();
    });
    if (!rows.length) {
      showEmptyTable(detailsBody, '暂无流量');
      return;
    }
    visibleRows.forEach((entry) => {
      const upload = nonNegativeNumber(entry.uploadBytes);
      const download = nonNegativeNumber(entry.downloadBytes);
      const row = document.createElement('tr');
      row.classList.toggle('is-active', matchesAnomaly(entry));
      appendTableCell(row, entry.date || '');
      appendTableCell(row, entry.deviceName || entry.deviceId || '-', '', entry.deviceName || entry.deviceId || '');
      appendTableCell(row, formatBytes(upload), 'num').dataset.label = '上传';
      appendTableCell(row, formatBytes(download), 'num').dataset.label = '下载';
      appendTableCell(row, formatBytes(upload + download), 'num').dataset.label = '总量';
      detailsBody.appendChild(row);
    });
  }

  /** @param {TrafficRow} row */
  function matchesAnomaly(row) {
    return Boolean(
      inspectedAnomaly && row.date === inspectedAnomaly.date && row.deviceId === inspectedAnomaly.deviceId
    );
  }

  /** @param {UserRecord} user @param {AnomalyRecord} [anomaly] */
  function openUserFromAnywhere(user, anomaly) {
    if (!user.id) return;
    const userId = user.id;
    runAction(null, (user.name || '用户') + ' 加载中', () =>
      loadUserOverview(userId, user.name || '未命名', false, anomaly)
    );
  }

  /** @param {HTMLSelectElement} field @param {string} key @param {boolean} [value] */
  function changedChoice(field, key, value) {
    return saved.get(field) === field.value ? {} : { [key]: value ?? (field.value || null) };
  }

  async function saveGlobalConfig() {
    const session = sessionSequence;
    if (!validateSubscriptionField('global')) return;
    if (
      hasRemovedLink(globalSubscriptionEl) &&
      !(await askConfirm('移除全局订阅地址？跟随全局的用户将不再收到这个地址。', '移除'))
    )
      return;
    if (session !== sessionSequence) return;
    const payload = {
      ...changedChoice(globalEnabledEl, 'enabled', globalEnabledEl.value === 'true'),
      ...changedChoice(
        globalCanEditManagedConfigEl,
        'canEditManagedConfig',
        globalCanEditManagedConfigEl.value === 'true'
      ),
      ...linkChange(globalSubscriptionEl),
      ...changedChoice(globalRuleProfileEl, 'ruleProfile'),
      ...changedChoice(globalPreferredRegionEl, 'preferredRegion'),
      ...changedChoice(globalRegionFallbackEl, 'regionFallback')
    };
    const data = await api('/api/admin/config', {
      method: 'POST',
      headers: { 'content-type': 'application/json' },
      body: JSON.stringify(payload)
    });
    if (session !== sessionSequence) return;
    applyGlobalConfig({ config: asRecord(data.config) || payload });
    await loadUsers();
    if (session !== sessionSequence) return;
    renderAll();
    setStatus('已保存，客户端会自动同步');
    showToast('全局配置已保存');
  }

  async function syncGlobalUsers() {
    const session = sessionSequence;
    if (globalSubscriptionEl.dataset.review) throw new Error('请先修复全局订阅地址');
    const confirmed = await askConfirm(
      '清除所有用户的个人订阅、规则和地区设置？将恢复全局配置，单独设置的编辑权限保持不变。此操作不可撤销，请输入“清除”确认。',
      '清除',
      '清除'
    );
    if (session !== sessionSequence) return;
    if (!confirmed) {
      setStatus('');
      return;
    }
    const data = await api('/api/admin/config/sync-users', { method: 'POST' });
    if (session !== sessionSequence) return;
    await loadUsers();
    if (session !== sessionSequence) return;
    renderAll();
    const message = '已清除 ' + nonNegativeNumber(data.clearedUsers) + ' 个覆盖';
    setStatus(message);
    showToast(message);
  }

  async function saveTrafficLimit() {
    const session = sessionSequence;
    const gb = Number(trafficLimitGbEl.value);
    const bytes =
      trafficLimitGbEl.value === saved.get(trafficLimitGbEl) ? state.quota.trafficLimitBytes : Math.round(gb * GIB);
    if (!Number.isFinite(gb) || bytes <= 0 || !Number.isSafeInteger(bytes)) {
      trafficLimitGbEl.setAttribute('aria-invalid', 'true');
      throw new Error('请输入有效的正数额度');
    }
    trafficLimitGbEl.removeAttribute('aria-invalid');
    const trafficPeriodStartedAt =
      trafficPeriodStartedAtEl.value === saved.get(trafficPeriodStartedAtEl)
        ? state.quota.trafficPeriodStartedAt
        : parseShanghaiDateTimeInput(trafficPeriodStartedAtEl.value);
    if (!trafficPeriodStartedAt) {
      trafficPeriodStartedAtEl.setAttribute('aria-invalid', 'true');
      throw new Error('请输入有效的开始时间');
    }
    trafficPeriodStartedAtEl.removeAttribute('aria-invalid');
    const trafficExpiresAt =
      trafficExpiresAtEl.value === saved.get(trafficExpiresAtEl)
        ? state.quota.trafficExpiresAt
        : parseShanghaiDateTimeInput(trafficExpiresAtEl.value);
    if (!trafficExpiresAt) {
      trafficExpiresAtEl.setAttribute('aria-invalid', 'true');
      throw new Error('请输入有效的到期时间');
    }
    trafficExpiresAtEl.removeAttribute('aria-invalid');
    if (dateValue(trafficPeriodStartedAt) >= dateValue(trafficExpiresAt)) {
      trafficPeriodStartedAtEl.setAttribute('aria-invalid', 'true');
      trafficExpiresAtEl.setAttribute('aria-invalid', 'true');
      throw new Error('开始时间必须早于到期时间');
    }
    const data = await api('/api/admin/traffic-limit', {
      method: 'POST',
      headers: { 'content-type': 'application/json' },
      body: JSON.stringify({
        trafficLimitBytes: bytes,
        trafficPeriodStartedAt: trafficPeriodStartedAt,
        trafficExpiresAt: trafficExpiresAt
      })
    });
    if (session !== sessionSequence) return;
    applyTrafficLimit({ trafficLimitBytes: bytes, trafficPeriodStartedAt, trafficExpiresAt, ...data });
    renderQuota();
    setStatus('流量设置已保存');
    showToast('流量设置已保存');
  }

  async function saveUserConfig() {
    if (!state.activeUserId) return;
    const session = sessionSequence;
    const userId = state.activeUserId;
    const userName = state.activeUserName;
    const sequence = state.userLoadSequence;
    const mode = getUserMode();
    if (mode === 'follow') return resetUserConfig();
    if (mode === 'custom') {
      if (!validateSubscriptionField('user')) return;
      if (hasRemovedLink(userSubscriptionEl) && userSubscriptionEl.dataset.inherited === 'true') {
        setFieldError(userSubscriptionEl, userSubscriptionError, '当前使用全局地址。如需停止下发，请选择停用。');
        return;
      }
      if (hasRemovedLink(userSubscriptionEl) && !(await askConfirm('移除个人订阅地址？此用户将改用全局订阅。', '移除')))
        return;
      if (session !== sessionSequence || !isCurrentUserContext(userId, sequence)) return;
    }
    const payload =
      mode === 'disabled'
        ? { enabled: false }
        : {
            ...changedChoice(userModeEl, 'enabled', true),
            ...linkChange(userSubscriptionEl),
            ...changedChoice(userRuleProfileEl, 'ruleProfile'),
            ...changedChoice(userPreferredRegionEl, 'preferredRegion'),
            ...changedChoice(userRegionFallbackEl, 'regionFallback')
          };
    const data = await api('/api/admin/users/' + encodeURIComponent(userId) + '/config', {
      method: 'POST',
      headers: { 'content-type': 'application/json' },
      body: JSON.stringify(payload)
    });
    if (session !== sessionSequence || !isCurrentUserContext(userId, sequence)) return;
    renderUserConfig(data);
    await loadUsers();
    if (session !== sessionSequence) return;
    renderAll();
    setStatus(userName + ' 已保存');
    showToast(userName + ' 配置已保存');
  }

  async function saveUserManagedConfigPermission() {
    if (!state.activeUserId) return;
    const session = sessionSequence;
    const userId = state.activeUserId;
    const userName = state.activeUserName;
    const sequence = state.userLoadSequence;
    const previousValue = userCanEditManagedConfigEl.dataset.savedValue || 'inherit';
    const selectedValue = userCanEditManagedConfigEl.value;
    const canEditManagedConfig = selectedValue === 'inherit' ? null : selectedValue === 'true';
    try {
      const data = await api('/api/admin/users/' + encodeURIComponent(userId) + '/config-permission', {
        method: 'POST',
        headers: { 'content-type': 'application/json' },
        body: JSON.stringify({ canEditManagedConfig: canEditManagedConfig })
      });
      if (session !== sessionSequence || !isCurrentUserContext(userId, sequence)) return;
      const acceptedOverride = data.canEditManagedConfigOverride;
      const user = state.users.find((entry) => entry.id === userId);
      if (user) user.canEditManagedConfigOverride = typeof acceptedOverride === 'boolean' ? acceptedOverride : null;
      if (state.mergePreviewState) resetMergePreview();
      userCanEditManagedConfigEl.value =
        typeof acceptedOverride === 'boolean' ? (acceptedOverride ? 'true' : 'false') : 'inherit';
      userCanEditManagedConfigEl.dataset.savedValue = userCanEditManagedConfigEl.value;
      const message =
        userName +
        (userCanEditManagedConfigEl.value === 'inherit'
          ? ' 已改为跟随全局'
          : userCanEditManagedConfigEl.value === 'true'
            ? ' 已允许自行配置'
            : ' 已禁止自行配置');
      setStatus(message);
      showToast(message);
    } catch (error) {
      if (session === sessionSequence && isCurrentUserContext(userId, sequence)) {
        userCanEditManagedConfigEl.value = previousValue;
      }
      throw error;
    }
  }

  async function resetUserConfig() {
    if (!state.activeUserId) return;
    const session = sessionSequence;
    const userId = state.activeUserId;
    const userName = state.activeUserName;
    const sequence = state.userLoadSequence;
    if (!(await askConfirm('移除“' + userName + '”的个人配置并改为跟随全局？', '重置'))) return;
    if (session !== sessionSequence || !isCurrentUserContext(userId, sequence)) return;
    const data = await api('/api/admin/users/' + encodeURIComponent(userId) + '/config/reset', { method: 'POST' });
    if (session !== sessionSequence || !isCurrentUserContext(userId, sequence)) return;
    renderUserConfig(data);
    await loadUsers();
    if (session !== sessionSequence) return;
    renderAll();
    setStatus(userName + ' 已重置为跟随全局');
    showToast(userName + ' 已重置');
  }

  async function saveUserProfile() {
    if (!state.activeUserId) return;
    const session = sessionSequence;
    const userId = state.activeUserId;
    const sequence = state.userLoadSequence;
    const name = userProfileNameEl.value.trim();
    clearFieldError(userProfileNameEl, userProfileNameError);
    if (!name || Array.from(name).length > 80 || hasControlCharacters(name)) {
      setFieldError(userProfileNameEl, userProfileNameError, '请输入 1 至 80 个有效字符');
      return;
    }
    const requestId = state.profileRequestId || createRequestId();
    state.profileRequestId = requestId;
    const data = await api('/api/admin/users/' + encodeURIComponent(userId) + '/profile', {
      method: 'POST',
      headers: { 'content-type': 'application/json' },
      body: JSON.stringify({ name: name, requestId: requestId })
    });
    if (session !== sessionSequence || !isCurrentUserContext(userId, sequence)) return;
    const profile = /** @type {UserRecord} */ (asRecord(data.user) || { id: userId, name: name });
    state.profileRequestId = '';
    state.activeUserName = profile.name || name;
    activeUserNameEl.textContent = state.activeUserName;
    userProfileNameEl.value = state.activeUserName;
    capture(profileForm);
    await loadUsers();
    if (session !== sessionSequence || !isCurrentUserContext(userId, sequence)) return;
    const refreshed = state.users.find((user) => user.id === userId) || profile;
    state.activeUserName = refreshed.name || state.activeUserName;
    for (const entry of state.anomalies) {
      if (entry.userId === userId) entry.userName = state.activeUserName;
    }
    if (anomalyUserId === userId) anomalySearch.value = state.activeUserName;
    renderAll();
    renderUserProfile(refreshed);
    revealSelectedUser(userId);
    setStatus('用户名已保存，客户端会自动同步');
    showToast('用户名已保存');
  }

  async function saveUserNotice() {
    if (!state.activeUserId) return;
    const session = sessionSequence;
    const userId = state.activeUserId;
    const sequence = state.userLoadSequence;
    const message = userNoticeMessage.value.trim();
    const durationMinutes = parseUserNoticeDuration(userNoticeDuration.value);
    clearFieldError(userNoticeMessage, userNoticeError);
    userNoticeDuration.removeAttribute('aria-invalid');
    if (!message || Array.from(message).length > 500 || hasControlCharacters(message)) {
      setFieldError(userNoticeMessage, userNoticeError, '请输入 1 至 500 个有效字符');
      return;
    }
    if (durationMinutes === null) {
      setFieldError(userNoticeDuration, userNoticeError, '持续时间请使用 5 分钟的整数倍（5 分钟至 7 天）');
      return;
    }
    const requestId = state.noticeRequestId || createRequestId();
    state.noticeRequestId = requestId;
    const response = await api('/api/admin/users/' + encodeURIComponent(userId) + '/notice', {
      method: 'POST',
      headers: { 'content-type': 'application/json' },
      body: JSON.stringify({
        enabled: true,
        message: message,
        tone: userNoticeTone.value === 'warning' ? 'warning' : 'info',
        durationMinutes: durationMinutes,
        requestId: requestId
      })
    });
    if (session !== sessionSequence || !isCurrentUserContext(userId, sequence)) return;
    applyNoticeChange(response, false);
    setStatus('定向通知已保存并重新计时');
    showToast('定向通知已保存并重新计时');
  }

  async function clearUserNotice() {
    if (!state.activeUserId) return;
    const session = sessionSequence;
    const userId = state.activeUserId;
    const sequence = state.userLoadSequence;
    const response = await api('/api/admin/users/' + encodeURIComponent(userId) + '/notice/reset', { method: 'POST' });
    if (session !== sessionSequence || !isCurrentUserContext(userId, sequence)) return;
    applyNoticeChange(response, hasDraft(noticeForm));
    setStatus('定向通知已停用');
    showToast('定向通知已停用');
  }

  /** @param {Record<string, unknown>} response @param {boolean} keepDraft */
  function applyNoticeChange(response, keepDraft) {
    state.noticeRequestId = '';
    const notice = /** @type {UserNoticeSummary | null} */ (asRecord(response.notice));
    if (!keepDraft) renderUserNotice(notice);
    applyNoticeReceipts({ notice });
    noticeReceiptSummary.textContent = '更新中';
    void refreshActiveUserNotice(true).catch(() => {
      noticeReceiptSummary.textContent = '暂未更新，请刷新回执';
    });
  }

  function renderConfigDistribution() {
    configDistributionEl.replaceChildren();
    const order = ['跟随全局', '单独订阅', '单独配置', '已停用', '未配置'];
    /** @type {Map<string, number>} */
    const counts = new Map();
    state.users.forEach((user) => {
      const key = subscriptionLabel(user);
      counts.set(key, (counts.get(key) || 0) + 1);
    });
    /** @type {[string, number][]} */
    const entries = order
      .map(/** @returns {[string, number]} */ (label) => [label, counts.get(label) || 0])
      .filter((entry) => entry[1] > 0);
    counts.forEach((count, label) => {
      if (!order.includes(label)) entries.push([label, count]);
    });
    if (!entries.length) {
      configDistributionEl.appendChild(createTextElement('p', 'muted', '暂无用户配置'));
      return;
    }
    entries.forEach((entry) => {
      const percent = state.users.length ? (entry[1] / state.users.length) * 100 : 0;
      const row = createButtonElement('distribution-row', '');
      row.addEventListener('click', () => showUsers(entry[0]));
      row.append(
        createTextElement('span', '', entry[0]),
        createBarTrack(percent),
        createTextElement('span', 'distribution-value', entry[1] + '（' + percent.toFixed(1) + '%）')
      );
      configDistributionEl.appendChild(row);
    });
  }

  function renderAnomalySummary() {
    const rows = state.anomalies;
    const users = new Set(rows.map((entry) => entry.userId || entry.userName).filter(Boolean));
    const maxUpload = rows.reduce((max, entry) => Math.max(max, nonNegativeNumber(entry.uploadBytes)), 0);
    const maxDownload = rows.reduce((max, entry) => Math.max(max, nonNegativeNumber(entry.downloadBytes)), 0);
    const latest = rows.reduce(
      (value, entry) => (dateValue(entry.createdAt) > dateValue(value) ? entry.createdAt || '' : value),
      ''
    );
    setStat('anomalyRecords', String(rows.length));
    setStat('anomalyUsers', String(users.size));
    const compact = window.innerWidth <= 430;
    const upload = formatBytes(maxUpload);
    const download = formatBytes(maxDownload);
    const latestTime = latest ? formatShortTime(latest) : '—';
    setStat('anomalyMaxUpload', compact ? formatCompactBytes(maxUpload) : upload, upload);
    setStat('anomalyMaxDownload', compact ? formatCompactBytes(maxDownload) : download, download);
    setStat('anomalyLatest', latestTime, latest ? formatTime(latest) : '');
  }

  function renderAnomalyDistribution() {
    anomalyDistributionEl.replaceChildren();
    /** @type {Map<string, number>} */
    const counts = new Map();
    state.anomalies.forEach((entry) => {
      const key = entry.userId || entry.userName || '未命名';
      counts.set(key, (counts.get(key) || 0) + 1);
    });
    const entries = Array.from(counts.entries()).sort((a, b) => b[1] - a[1]);
    const top = entries.slice(0, 5);
    const other = entries.slice(5).reduce((sum, entry) => sum + entry[1], 0);
    otherAnomalyCountEl.textContent = other + ' 条';
    if (!top.length) {
      anomalyDistributionEl.appendChild(createTextElement('p', 'muted', '暂无异常记录'));
      return;
    }
    const max = Math.max(1, top[0][1]);
    top.forEach((entry) => {
      const percent = state.anomalies.length ? (entry[1] / state.anomalies.length) * 100 : 0;
      const row = createButtonElement('distribution-row', '');
      const item = state.anomalies.find((item) => (item.userId || item.userName) === entry[0]);
      const name = item?.userName || entry[0];
      row.title = name;
      row.addEventListener('click', () => showAnomalies(item?.userId, name));
      row.append(
        createTextElement('span', '', name),
        createBarTrack(Math.max(4, (entry[1] / max) * 100)),
        createTextElement('span', 'distribution-value', entry[1] + ' 条，' + percent.toFixed(1) + '%')
      );
      anomalyDistributionEl.appendChild(row);
    });
  }

  function resetAnomalyPageAndRender() {
    state.anomalyPage = 1;
    renderAnomalies();
  }

  function getFilteredSortedAnomalies() {
    const search = anomalySearch.value.trim().toLocaleLowerCase('zh-CN');
    return state.anomalies
      .filter((entry) => {
        if (anomalyUserId) return entry.userId === anomalyUserId;
        if (!search) return true;
        const value = [entry.userName, entry.userId, entry.deviceName, entry.deviceId]
          .filter(Boolean)
          .join('\n')
          .toLocaleLowerCase('zh-CN');
        return value.includes(search);
      })
      .sort((a, b) => {
        const result =
          state.anomalySort.key === 'createdAt'
            ? dateValue(a.createdAt) - dateValue(b.createdAt)
            : state.anomalySort.key === 'uploadBytes'
              ? nonNegativeNumber(a.uploadBytes) - nonNegativeNumber(b.uploadBytes)
              : nonNegativeNumber(a.downloadBytes) - nonNegativeNumber(b.downloadBytes);
        return state.anomalySort.direction === 'asc' ? result : -result;
      });
  }

  function renderAnomalies() {
    const filtered = getFilteredSortedAnomalies();
    const totalPages = Math.max(1, Math.ceil(filtered.length / state.anomalyPageSize));
    state.anomalyPage = Math.min(state.anomalyPage, totalPages);
    const start = (state.anomalyPage - 1) * state.anomalyPageSize;
    const visible = filtered.slice(start, start + state.anomalyPageSize);
    anomaliesBody.closest('table')?.deleteCaption();
    anomaliesBody.replaceChildren();
    if (!visible.length) {
      showEmptyTable(anomaliesBody, state.anomalies.length ? '没有匹配的记录，请更改筛选条件' : '暂无流量突增记录');
    } else {
      visible.forEach((entry) => {
        const user = state.users.find((candidate) => candidate.id === entry.userId);
        const upload = nonNegativeNumber(entry.uploadBytes);
        const download = nonNegativeNumber(entry.downloadBytes);
        const row = document.createElement('tr');
        const nameCell = appendTableCell(row, '', 'name-cell');
        const userButton = createButtonElement('user-link', entry.userName || entry.userId || '-');
        userButton.disabled = !user;
        nameCell.appendChild(userButton);
        appendTableCell(row, entry.deviceName || entry.deviceId || '-', '', entry.deviceName || entry.deviceId || '');
        appendTableCell(row, entry.date || '-');
        appendTableCell(row, formatBytes(upload), 'num danger-text');
        appendTableCell(row, formatBytes(download), 'num danger-text');
        appendTableCell(
          row,
          formatBytes(upload + download),
          'num danger-text mobile-anomaly-total',
          '上传 ' + formatBytes(upload) + '，下载 ' + formatBytes(download)
        );
        appendTableCell(row).appendChild(createAnomalyReason(entry.reason));
        appendTableCell(row, formatTime(entry.createdAt));
        const actionCell = appendTableCell(row);
        const detailButton = createButtonElement('button secondary small', '详情');
        detailButton.disabled = !user;
        actionCell.appendChild(detailButton);
        if (user) {
          userButton.addEventListener('click', () => openUserFromAnywhere(user, entry));
          detailButton.addEventListener('click', () => openUserFromAnywhere(user, entry));
        }
        anomaliesBody.appendChild(row);
      });
    }
    clearAnomalyFilters.hidden = !anomalySearch.value && !anomalyUserId;
    anomalyCountEl.textContent = filtered.length + ' 条';
    anomalyPageSummary.textContent =
      filtered.length + ' 条' + (filtered.length ? '，' + state.anomalyPage + '/' + totalPages + ' 页' : '');
    renderPagination(anomalyPagination, state.anomalyPage, totalPages, (page) => {
      state.anomalyPage = page;
      renderAnomalies();
    });
  }

  function populateMergeTargets() {
    const selected = mergeTargetEl.value;
    mergeTargetEl.replaceChildren();
    const placeholder = createTextElement('option', '', '选择保留的用户');
    if (placeholder instanceof HTMLOptionElement) placeholder.value = '';
    mergeTargetEl.appendChild(placeholder);
    state.users.forEach((user) => {
      if (!user.id || user.id === state.activeUserId) return;
      const option = document.createElement('option');
      option.value = user.id;
      option.textContent = user.name || '未命名';
      mergeTargetEl.appendChild(option);
    });
    if (Array.from(mergeTargetEl.options).some((option) => option.value === selected)) mergeTargetEl.value = selected;
    previewMergeButton.disabled = !state.activeUserId || !mergeTargetEl.value;
  }

  function resetMergePreview() {
    state.mergePreviewSequence += 1;
    state.mergePreviewState = null;
    state.mergeRequestId = '';
    mergePreviewEl.classList.add('hidden');
    mergeConflictEl.classList.add('hidden');
    mergeResolutionEl.value = '';
    mergePreviewSummary.replaceChildren();
    previewMergeButton.disabled = !state.activeUserId || !mergeTargetEl.value;
    confirmMergeButton.disabled = true;
  }

  async function previewUserMerge() {
    const targetUserId = mergeTargetEl.value;
    if (!state.activeUserId || !targetUserId || state.activeUserId === targetUserId) return;
    const session = sessionSequence;
    const sourceUserId = state.activeUserId;
    const sequence = ++state.mergePreviewSequence;
    const data = await api(
      '/api/admin/users/' +
        encodeURIComponent(sourceUserId) +
        '/merge-preview?targetUserId=' +
        encodeURIComponent(targetUserId)
    );
    if (
      session !== sessionSequence ||
      sequence !== state.mergePreviewSequence ||
      sourceUserId !== state.activeUserId ||
      targetUserId !== mergeTargetEl.value
    ) {
      return;
    }
    const preview = asRecord(data.preview) || data;
    const conflict = hasConfigConflict(data, preview);
    state.mergePreviewState = {
      targetUserId: targetUserId,
      conflict: conflict,
      source: /** @type {UserRecord | null} */ (asRecord(preview.source) || asRecord(data.source)),
      target: /** @type {UserRecord | null} */ (asRecord(preview.target) || asRecord(data.target))
    };
    state.mergeRequestId = createRequestId();
    renderMergePreview(targetUserId, conflict, state.mergePreviewState.source, state.mergePreviewState.target);
    setStatus('');
  }

  /**
   * @param {Record<string, unknown>} data
   * @param {Record<string, unknown>} preview
   * @returns {boolean}
   */
  function hasConfigConflict(data, preview) {
    const conflicts = asRecord(preview.conflicts);
    const previewConfig = asRecord(preview.config);
    const dataConfig = asRecord(data.config);
    const raw =
      preview.configConflict !== undefined
        ? preview.configConflict
        : data.configConflict !== undefined
          ? data.configConflict
          : previewConfig && previewConfig.conflict !== undefined
            ? previewConfig.conflict
            : dataConfig && dataConfig.conflict !== undefined
              ? dataConfig.conflict
              : preview.requiresConfigResolution !== undefined
                ? preview.requiresConfigResolution
                : data.requiresConfigResolution !== undefined
                  ? data.requiresConfigResolution
                  : conflicts && conflicts.config !== undefined
                    ? conflicts.config
                    : false;
    const rawRecord = asRecord(raw);
    if (rawRecord) {
      if (rawRecord.hasConflict !== undefined) return Boolean(rawRecord.hasConflict);
      if (rawRecord.required !== undefined) return Boolean(rawRecord.required);
      return Object.keys(rawRecord).length > 0;
    }
    return Boolean(raw);
  }

  /**
   * @param {string} targetUserId
   * @param {boolean} conflict
   * @param {UserRecord | null} previewSource
   * @param {UserRecord | null} previewTarget
   */
  function renderMergePreview(targetUserId, conflict, previewSource, previewTarget) {
    const source = Object.assign(
      {},
      state.users.find((user) => user.id === state.activeUserId) || {},
      previewSource || {}
    );
    const target = Object.assign({}, state.users.find((user) => user.id === targetUserId) || {}, previewTarget || {});
    mergePreviewSummary.replaceChildren();
    mergePreviewSummary.appendChild(
      createPreviewCard('当前用户', source.name || state.activeUserName || '未命名', source)
    );
    mergePreviewSummary.appendChild(createPreviewCard('目标用户', target.name || '未命名', target));
    mergeConflictEl.classList.toggle('hidden', !conflict);
    mergeResolutionEl.value = '';
    mergePreviewEl.classList.remove('hidden');
    updateMergeConfirmState();
  }

  /**
   * @param {string} label
   * @param {string} name
   * @param {UserRecord} user
   */
  function createPreviewCard(label, name, user) {
    const card = document.createElement('div');
    card.className = 'preview-card';
    const title = document.createElement('strong');
    title.textContent = label + '：' + name;
    const permission = user.canEditManagedConfigOverride;
    card.append(
      title,
      createTextElement(
        'span',
        '',
        '去重设备 ' + nonNegativeNumber(user.devices) + '，设备记录 ' + nonNegativeNumber(user.deviceRecords)
      ),
      createTextElement('span', '', '累计流量 ' + formatBytes(totalBytes(user))),
      createTextElement('span', '', '订阅 ' + subscriptionLabel(user)),
      createTextElement('span', '', '编辑权限 ' + (permission == null ? '跟随全局' : permission ? '允许' : '禁止'))
    );
    return card;
  }

  function updateMergeConfirmState() {
    const needsResolution = Boolean(state.mergePreviewState && state.mergePreviewState.conflict);
    const hasResolution = !needsResolution || Boolean(mergeResolutionEl.value);
    confirmMergeButton.disabled = !state.mergePreviewState || !hasResolution || state.activeRequests > 0;
  }

  async function mergeUsers() {
    if (!state.mergePreviewState || state.mergePreviewState.targetUserId !== mergeTargetEl.value) return;
    if (state.mergePreviewState.conflict && !mergeResolutionEl.value) {
      mergeResolutionEl.focus();
      setStatus('请选择配置处理方式');
      return;
    }
    const session = sessionSequence;
    const sourceUserId = state.activeUserId;
    const sourceSequence = state.userLoadSequence;
    const previewState = state.mergePreviewState;
    const targetUserId = state.mergePreviewState.targetUserId;
    const target = state.users.find((user) => user.id === targetUserId);
    const targetName = target ? target.name || '未命名' : '目标用户';
    if (personalForms.some(hasDraft)) throw new Error('请先保存当前用户的修改再合并');
    const resolution = previewState.conflict ? mergeResolutionEl.value : undefined;
    const effect =
      resolution === 'reset_to_global'
        ? '配置和编辑权限都将恢复全局设置。'
        : resolution === 'use_source'
          ? '将使用当前用户的配置和编辑权限。'
          : resolution === 'keep_target'
            ? '将保留目标配置。目标未单设编辑权限时，沿用当前用户的权限设置。'
            : '';
    const confirmed = await askConfirm(
      '“' + state.activeUserName + '”的设备和流量将并入“' + targetName + '”。' + effect + '合并后不能撤销。',
      '合并'
    );
    if (session !== sessionSequence) return;
    if (!confirmed) {
      setStatus('');
      return;
    }
    if (!isCurrentUserContext(sourceUserId, sourceSequence) || state.mergePreviewState !== previewState) return;
    const payload = {
      targetUserId: targetUserId,
      configResolution: resolution,
      requestId: state.mergeRequestId || createRequestId()
    };
    try {
      await api('/api/admin/users/' + encodeURIComponent(sourceUserId) + '/merge', {
        method: 'POST',
        headers: { 'content-type': 'application/json' },
        body: JSON.stringify(payload)
      });
    } catch (error) {
      if (session !== sessionSequence) return;
      if (isApiError(error) && error.status === 409) {
        if (!isCurrentUserContext(sourceUserId, sourceSequence) || state.mergePreviewState !== previewState) return;
        const errorCode = error.data && typeof error.data.code === 'string' ? error.data.code : '';
        if (errorCode === 'CONFIG_CONFLICT') {
          state.mergePreviewState.conflict = true;
          mergeConflictEl.classList.remove('hidden');
          mergeResolutionEl.value = '';
          setStatus('配置存在冲突，请选择处理方式后重试');
          return;
        }
        state.mergeRequestId = '';
        mergeConflictEl.classList.add('hidden');
        mergeResolutionEl.value = '';
        const message = formatAdminError(error);
        try {
          await previewUserMerge();
        } catch (previewError) {
          if (isSessionLockedError(previewError) || session !== sessionSequence) return;
          if (isAuthError(previewError)) throw previewError;
          resetMergePreview();
        }
        if (session !== sessionSequence) return;
        setStatus(message);
        showToast(message, true);
        return;
      }
      throw error;
    }
    if (session !== sessionSequence) return;
    closeUserContext();
    const sequence = state.userLoadSequence;
    const view = state.view;
    await loadAll(false);
    if (session !== sessionSequence || sequence !== state.userLoadSequence || view !== state.view) return;
    const refreshedTarget = state.users.find((user) => user.id === targetUserId);
    if (refreshedTarget) {
      await loadUserOverview(targetUserId, refreshedTarget.name || targetName);
      if (session !== sessionSequence) return;
    } else {
      closeUserContext();
    }
    setStatus('用户已合并');
    showToast('用户已合并');
  }

  /**
   * @param {string} message
   * @param {string} acceptLabel
   * @param {string} [phrase]
   * @returns {Promise<boolean>}
   */
  function askConfirm(message, acceptLabel, phrase) {
    if (confirmDialog.open) return Promise.resolve(false);
    if (typeof confirmDialog.showModal !== 'function') return Promise.resolve(window.confirm(message));
    confirmText.textContent = message;
    confirmAccept.textContent = acceptLabel;
    confirmPhraseWrap.classList.toggle('hidden', !phrase);
    confirmPhrase.value = '';
    confirmAccept.disabled = Boolean(phrase);
    const onInput = () => {
      confirmAccept.disabled = Boolean(phrase) && confirmPhrase.value.trim() !== phrase;
    };
    confirmPhrase.addEventListener('input', onInput);
    confirmDialog.returnValue = '';
    confirmDialog.showModal();
    if (phrase) confirmPhrase.focus();
    return new Promise((resolve) => {
      confirmDialog.addEventListener(
        'close',
        () => {
          confirmPhrase.removeEventListener('input', onInput);
          const accepted = confirmDialog.returnValue === 'confirm';
          confirmDialog.returnValue = '';
          resolve(accepted);
        },
        { once: true }
      );
    });
  }

  /**
   * @param {HTMLElement} container
   * @param {number} page
   * @param {number} totalPages
   * @param {(page: number) => void} onSelect
   */
  function renderPagination(container, page, totalPages, onSelect) {
    const restoreFocus = container.contains(document.activeElement);
    container.replaceChildren();
    container.hidden = totalPages <= 1;
    if (container.hidden) return;
    const previous = createPagerButton('chevron-left', page === 1, () => onSelect(page - 1), '上一页', true);
    container.appendChild(previous);
    paginationItems(page, totalPages).forEach((item) => {
      if (item === 'ellipsis') {
        const span = document.createElement('span');
        span.className = 'muted';
        span.textContent = '…';
        container.appendChild(span);
      } else {
        const button = createPagerButton(String(item), false, () => onSelect(item), '第 ' + item + ' 页', false);
        button.classList.toggle('is-active', item === page);
        button.setAttribute('aria-current', item === page ? 'page' : 'false');
        container.appendChild(button);
      }
    });
    container.appendChild(
      createPagerButton('chevron-right', page === totalPages, () => onSelect(page + 1), '下一页', true)
    );
    const currentPage = container.querySelector('button.is-active');
    if (restoreFocus && currentPage instanceof HTMLButtonElement) currentPage.focus({ preventScroll: true });
  }

  /**
   * @param {number} page
   * @param {number} totalPages
   * @returns {(number | 'ellipsis')[]}
   */
  function paginationItems(page, totalPages) {
    if ((window.innerWidth || document.documentElement.clientWidth || 1280) <= 430 && totalPages > 3) {
      const compactPages = Array.from(new Set([1, page, totalPages])).sort((a, b) => a - b);
      /** @type {(number | 'ellipsis')[]} */
      const compactResult = [];
      compactPages.forEach((value, index) => {
        if (index && value - compactPages[index - 1] > 1) compactResult.push('ellipsis');
        compactResult.push(value);
      });
      return compactResult;
    }
    if (totalPages <= 5) return Array.from({ length: totalPages }, (_, index) => index + 1);
    const pages = new Set([1, totalPages, page - 1, page, page + 1]);
    const sorted = Array.from(pages)
      .filter((value) => value >= 1 && value <= totalPages)
      .sort((a, b) => a - b);
    /** @type {(number | 'ellipsis')[]} */
    const result = [];
    sorted.forEach((value, index) => {
      if (index && value - sorted[index - 1] > 1) result.push('ellipsis');
      result.push(value);
    });
    return result;
  }

  /**
   * @param {string} content
   * @param {boolean} disabled
   * @param {() => void} onClick
   * @param {string} label
   * @param {boolean} iconOnly
   */
  function createPagerButton(content, disabled, onClick, label, iconOnly) {
    const button = document.createElement('button');
    button.className = 'pager-button';
    button.type = 'button';
    button.disabled = disabled;
    if (iconOnly) button.appendChild(createSvgIcon(content));
    else button.textContent = content;
    button.setAttribute('aria-label', label);
    button.addEventListener('click', onClick);
    return button;
  }

  /** @param {UserRecord} user */
  function subscriptionLabel(user) {
    return user.subscriptionNeedsReview ? '待修复' : user.subscriptionState || '未配置';
  }

  function updateReviewLink() {
    const global = globalSubscriptionEl.dataset.review === 'global';
    const count = state.users.filter((user) => user.subscriptionNeedsReview).length;
    reviewLink.hidden = !global && !count;
    reviewLink.textContent = global ? '全局订阅待修复' : count + ' 人待修复';
    syncGlobalUsersButton.disabled =
      global ||
      hasDraft(globalForm) ||
      globalForm.hasAttribute('data-writing') ||
      syncGlobalUsersButton.hasAttribute('aria-busy');
    syncGlobalUsersButton.title = global ? '请先修复全局地址' : hasDraft(globalForm) ? '请先保存全局配置' : '';
  }

  /** @param {HTMLInputElement} input */
  function hasRemovedLink(input) {
    return !input.value.trim() && Boolean(saved.get(input));
  }

  /** @param {HTMLInputElement} input */
  function linkChange(input) {
    const value = input.value.trim();
    if (value === saved.get(input)) return {};
    return { subscriptionUrl: value || null };
  }

  /** @param {'global'|'user'} scope */
  function maskLink(scope) {
    const button = requireById(scope + 'Reveal', HTMLButtonElement);
    const input = scope === 'global' ? globalSubscriptionEl : userSubscriptionEl;
    input.type = 'password';
    button.setAttribute('aria-label', '显示订阅链接');
    button.textContent = '显示';
    button.setAttribute('aria-pressed', 'false');
  }

  /**
   * @param {'global'|'user'} scope
   * @param {AdminConfig} config
   */
  function resetSubscription(scope, config) {
    const input = scope === 'global' ? globalSubscriptionEl : userSubscriptionEl;
    const note = requireById(scope + 'Review', HTMLElement);
    input.value = config.subscriptionUrl || '';

    input.dataset.review = config.subscriptionReviewSource || '';
    clearFieldError(input, scope === 'global' ? globalSubscriptionError : userSubscriptionError);
    maskLink(scope);
    note.hidden = !config.subscriptionNeedsReview;
    const inherited = scope === 'user' && input.dataset.review === 'global';
    requireById(scope + 'Clear', HTMLButtonElement).hidden = inherited;
    const message = note.querySelector('span');
    if (message)
      message.textContent = note.hidden
        ? ''
        : inherited
          ? '全局地址待修复，可改用个人订阅。'
          : '原地址不符合规则，已保留。请填写新的公网 HTTPS 地址，留空不会覆盖。';
  }

  /** @param {'global'|'user'} scope */
  function bindLink(scope) {
    const input = scope === 'global' ? globalSubscriptionEl : userSubscriptionEl;
    const button = requireById(scope + 'Reveal', HTMLButtonElement);
    button.addEventListener('click', () => {
      if (input.type === 'text') return maskLink(scope);
      input.type = 'text';
      button.textContent = '隐藏';
      button.setAttribute('aria-label', '隐藏订阅链接');
      button.setAttribute('aria-pressed', 'true');
    });
    input.addEventListener('input', () =>
      clearFieldError(input, scope === 'global' ? globalSubscriptionError : userSubscriptionError)
    );
    requireById(scope + 'Clear', HTMLButtonElement).addEventListener('click', () => {
      const session = sessionSequence,
        sequence = state.userLoadSequence;
      const userId = state.activeUserId;
      const clear = requireById(scope + 'Clear', HTMLButtonElement);
      if (hasDraft(scope === 'global' ? globalForm : personalForm)) {
        showToast('请先保存或撤销当前配置的修改', true);
        return;
      }
      runAction(clear, '清除中', async () => {
        if (
          !(await askConfirm(
            scope === 'global' ? '清除已保留的全局订阅地址？' : '清除已保留的个人地址？此用户将改用全局订阅。',
            '清除'
          ))
        )
          return;
        if (session !== sessionSequence || (scope === 'user' && !isCurrentUserContext(userId, sequence))) return;
        const result = await api(
          scope === 'global' ? '/api/admin/config' : '/api/admin/users/' + encodeURIComponent(userId) + '/config',
          {
            method: 'POST',
            headers: { 'content-type': 'application/json' },
            body: JSON.stringify({ subscriptionUrl: null })
          }
        );
        if (session !== sessionSequence) return;
        if (scope === 'global') applyGlobalConfig(result);
        else if (isCurrentUserContext(userId, sequence)) renderUserConfig(result);
        await loadUsers();
        if (session === sessionSequence) {
          renderAll();
          setStatus('订阅地址已清除');
          showToast('订阅地址已清除');
        }
      });
    });
  }

  /** @param {'global' | 'user'} prefix */
  function validateSubscriptionField(prefix) {
    const input = prefix === 'global' ? globalSubscriptionEl : userSubscriptionEl;
    const errorEl = prefix === 'global' ? globalSubscriptionError : userSubscriptionError;
    const value = input.value.trim();
    input.removeAttribute('aria-invalid');
    errorEl.textContent = '';
    if (value && (!/^https:\/\//i.test(value) || value.includes('#'))) {
      const message = '请填写不含片段的公网 HTTPS 订阅地址';
      setFieldError(input, errorEl, message);
      return false;
    }
    return true;
  }

  /**
   * @param {HTMLElement} input
   * @param {HTMLElement} errorEl
   * @param {string} message
   */
  function setFieldError(input, errorEl, message) {
    const form = input.closest('form');
    if (form) form.inert = false;
    input.setAttribute('aria-invalid', 'true');
    errorEl.textContent = message;
    setStatus(message);
    input.focus();
  }

  /**
   * @param {HTMLElement} input
   * @param {HTMLElement} errorEl
   */
  function clearFieldError(input, errorEl) {
    input.removeAttribute('aria-invalid');
    errorEl.textContent = '';
  }

  /** @param {string} value */
  function hasControlCharacters(value) {
    return Array.from(value).some((character) => {
      const codePoint = character.codePointAt(0) || 0;
      return codePoint <= 31 || (codePoint >= 127 && codePoint <= 159);
    });
  }

  /** @param {HTMLSelectElement} field @param {HTMLSelectElement} global @param {string} [value] @param {string} [effective] */
  function setInheritedChoice(field, global, value, effective) {
    const inherited = (!value && effective) || saved.get(global);
    field.dataset.inherited = inherited || '';
    const label = Array.from(global.options).find((option) => option.value === inherited)?.text;
    if (field.options[0].value !== '') field.prepend(new Option('', ''));
    field.options[0].text = label ? '跟随全局（' + label + '）' : '跟随全局';
    field.value = value || '';
  }

  /** @returns {UserConfigMode} */
  function getUserMode() {
    return userModeEl.value === 'custom' || userModeEl.value === 'disabled' ? userModeEl.value : 'follow';
  }

  /** @param {UserConfigMode} mode */
  function setUserMode(mode) {
    userModeEl.value = mode;
    updateUserModeState();
  }

  /**
   * @param {AdminConfig | null} override
   * @returns {UserConfigMode}
   */
  function getUserModeFromConfig(override) {
    if (!override) return 'follow';
    return override.enabled === false ? 'disabled' : 'custom';
  }

  function updateUserModeState() {
    const editable = getUserMode() === 'custom';
    userSubscriptionEl.disabled = !editable;
    userRuleProfileEl.disabled = !editable;
    userPreferredRegionEl.disabled = !editable;
    userRegionFallbackEl.disabled =
      !editable || (userPreferredRegionEl.value || userPreferredRegionEl.dataset.inherited) === 'auto';
    saveUserConfigButton.disabled = getUserMode() === 'follow' && resetUserConfigButton.disabled;
  }

  function updateGlobalRegionFallbackState() {
    globalRegionFallbackEl.disabled = globalPreferredRegionEl.value === 'auto';
  }

  /**
   * @param {string} userId
   * @param {number} sequence
   */
  function isCurrentUserContext(userId, sequence) {
    return state.activeUserId === userId && state.userLoadSequence === sequence;
  }

  /** @param {AdminConfig} config */
  function setGlobalSubscriptionState(config) {
    updateReviewLink();
    if (config.subscriptionNeedsReview) return setSubscriptionChip(globalSubscriptionState, '待修复');
    if (config.enabled === false) return setSubscriptionChip(globalSubscriptionState, '已停用');
    if (config.subscriptionUrl) return setSubscriptionChip(globalSubscriptionState, '已设置');
    setSubscriptionChip(globalSubscriptionState, '未配置');
  }

  /**
   * @param {AdminConfig | null} effective
   * @param {AdminConfig | null} override
   */
  function setUserSubscriptionState(effective, override) {
    if (effective?.subscriptionNeedsReview) return setSubscriptionChip(userSubscriptionState, '待修复');
    if (effective?.enabled === false || override?.enabled === false)
      return setSubscriptionChip(userSubscriptionState, '已停用');
    if (override && override.subscriptionUrl) return setSubscriptionChip(userSubscriptionState, '单独订阅');
    if (override) return setSubscriptionChip(userSubscriptionState, '单独配置');
    if (effective && effective.subscriptionUrl) return setSubscriptionChip(userSubscriptionState, '跟随全局');
    setSubscriptionChip(userSubscriptionState, '未配置');
  }

  /**
   * @param {HTMLElement} element
   * @param {string} text
   */
  function setSubscriptionChip(element, text) {
    element.textContent = text;
    element.className = 'chip ' + subscriptionClass(text);
  }

  /** @param {string | undefined} value */
  function createSubscriptionBadge(value) {
    const text = value || '未配置';
    return createTextElement('span', 'chip ' + subscriptionClass(text), text);
  }

  /** @param {string} value */
  function subscriptionClass(value) {
    if (value === '已设置' || value === '跟随全局') return 'green';
    if (value === '单独订阅') return 'blue';
    if (value === '单独配置') return 'orange';
    if (value === '已停用') return 'gray';
    return 'red';
  }

  function aggregateUsers() {
    const totals = { devices: 0, upload: 0, download: 0, anomalies: 0 };
    state.users.forEach((user) => {
      totals.devices += nonNegativeNumber(user.devices);
      totals.upload += nonNegativeNumber(user.uploadBytes);
      totals.download += nonNegativeNumber(user.downloadBytes);
      totals.anomalies += nonNegativeNumber(user.anomalies);
    });
    return totals;
  }

  /**
   * @param {UserRecord} a
   * @param {UserRecord} b
   * @param {UserSortKey} key
   */
  function compareUserValue(a, b, key) {
    if (key === 'name') return String(a.name || '').localeCompare(String(b.name || ''), 'zh-CN');
    if (key === 'subscriptionState') return subscriptionLabel(a).localeCompare(subscriptionLabel(b), 'zh-CN');
    if (key === 'lastSeenAt') return dateValue(a.lastSeenAt) - dateValue(b.lastSeenAt);
    if (key === 'totalBytes') return totalBytes(a) - totalBytes(b);
    if (key === 'devices') return nonNegativeNumber(a.devices) - nonNegativeNumber(b.devices);
    if (key === 'uploadBytes') return nonNegativeNumber(a.uploadBytes) - nonNegativeNumber(b.uploadBytes);
    if (key === 'downloadBytes') return nonNegativeNumber(a.downloadBytes) - nonNegativeNumber(b.downloadBytes);
    return nonNegativeNumber(a.anomalies) - nonNegativeNumber(b.anomalies);
  }

  /** @param {UserRecord} user */
  function totalBytes(user) {
    return nonNegativeNumber(user.uploadBytes) + nonNegativeNumber(user.downloadBytes);
  }

  /**
   * @param {string} name
   * @param {string} value
   * @param {string} [title]
   */
  function setStat(name, value, title) {
    queryHtmlAll('[data-stat="' + name + '"]').forEach((element) => {
      element.textContent = value;
      element.title = title || value;
    });
  }

  /** @param {string} message */
  function setStatus(message) {
    statusEl.textContent = message;
    statusEl.title = message;
  }

  /**
   * @param {string} message
   * @param {boolean} [error]
   */
  function showToast(message, error) {
    window.clearTimeout(toastTimer);
    toast.textContent = message;
    toast.classList.toggle('is-error', Boolean(error));
    toast.classList.add('is-visible');
    toastTimer = window.setTimeout(() => toast.classList.remove('is-visible'), 2600);
  }

  /** @param {string | undefined} value */
  function createAnomalyReason(value) {
    const text = value === 'traffic_spike' || !value ? '流量突增' : String(value);
    return createTextElement('span', 'chip red', text);
  }

  /** @param {unknown} value */
  function normalizeRuleProfile(value) {
    return value === 'subscription' ? 'subscription' : 'ruleset';
  }

  /** @param {unknown} value */
  function normalizePreferredRegion(value) {
    return typeof value === 'string' && ['auto', 'jp', 'hk', 'tw', 'sg', 'us', 'kr'].includes(value) ? value : 'jp';
  }

  /** @param {unknown} value */
  function normalizeRegionFallback(value) {
    return value === 'strict' ? 'strict' : 'global';
  }

  /** @param {unknown} value */
  function positiveNumber(value) {
    const number = Number(value);
    return Number.isFinite(number) && number > 0 ? number : 0;
  }

  /** @param {unknown} value */
  function nonNegativeNumber(value) {
    const number = Number(value);
    return Number.isFinite(number) && number > 0 ? number : 0;
  }

  /** @param {unknown} value */
  function dateValue(value) {
    if (value instanceof Date) {
      const time = value.getTime();
      return Number.isFinite(time) ? time : 0;
    }
    if (typeof value !== 'string' && typeof value !== 'number') return 0;
    const time = value ? new Date(value).getTime() : 0;
    return Number.isFinite(time) ? time : 0;
  }

  /**
   * @param {unknown} value
   * @returns {TrendPoint | null}
   */
  function normalizeTrendPoint(value) {
    const record = asRecord(value);
    if (!record) return null;
    const key = typeof record.key === 'string' ? record.key : '';
    const label = typeof record.label === 'string' ? record.label : key;
    if (!key || !label) return null;
    return {
      key: key,
      label: label,
      uploadBytes: nonNegativeNumber(record.uploadBytes),
      downloadBytes: nonNegativeNumber(record.downloadBytes)
    };
  }

  /** @param {unknown} value */
  function normalizeTrafficExpiry(value) {
    const time = dateValue(value);
    return time > 0 ? new Date(time).toISOString() : DEFAULT_TRAFFIC_EXPIRY;
  }

  /** @param {unknown} value */
  function normalizeTrafficPeriodStart(value) {
    const time = dateValue(value);
    return time > 0 ? new Date(time).toISOString() : DEFAULT_TRAFFIC_PERIOD_START;
  }

  /**
   * @param {number} time
   * @returns {ShanghaiDateParts | null}
   */
  function getShanghaiParts(time) {
    if (!Number.isFinite(time) || time <= 0) return null;
    const parts = shanghaiPartsFormatter.formatToParts(new Date(time));
    const result = { year: '', month: '', day: '', hour: '', minute: '', second: '' };
    parts.forEach((part) => {
      if (part.type === 'year') result.year = part.value;
      else if (part.type === 'month') result.month = part.value;
      else if (part.type === 'day') result.day = part.value;
      else if (part.type === 'hour') result.hour = part.value === '24' ? '00' : part.value;
      else if (part.type === 'minute') result.minute = part.value;
      else if (part.type === 'second') result.second = part.value;
    });
    return result.year ? result : null;
  }

  /** @param {unknown} value */
  function shanghaiDateKey(value) {
    const parts = getShanghaiParts(dateValue(value));
    if (!parts) return '';
    return parts.year + '-' + parts.month + '-' + parts.day;
  }

  /** @param {unknown} value */
  function formatShanghaiDateTime(value) {
    const parts = getShanghaiParts(dateValue(value));
    if (!parts) return '—';
    return parts.year + '/' + parts.month + '/' + parts.day + ' ' + parts.hour + ':' + parts.minute;
  }

  /** @param {unknown} value */
  function formatShanghaiDateTimeInput(value) {
    const parts = getShanghaiParts(dateValue(value));
    if (!parts) return '';
    return parts.year + '-' + parts.month + '-' + parts.day + 'T' + parts.hour + ':' + parts.minute;
  }

  /** @param {unknown} value */
  function parseShanghaiDateTimeInput(value) {
    const trimmed = String(value || '').trim();
    const match = /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2})$/.exec(trimmed);
    if (!match) return '';
    const time = Date.UTC(
      Number(match[1]),
      Number(match[2]) - 1,
      Number(match[3]),
      Number(match[4]) - 8,
      Number(match[5])
    );
    if (!Number.isFinite(time)) return '';
    const iso = new Date(time).toISOString();
    return formatShanghaiDateTimeInput(iso) === trimmed ? iso : '';
  }

  /**
   * @param {unknown} value
   * @returns {number | null}
   */
  function parseUserNoticeDuration(value) {
    const text = String(value || '').trim();
    if (!/^(?:0|[1-9]\d*)$/.test(text)) return null;
    const minutes = Number(text);
    if (
      !Number.isSafeInteger(minutes) ||
      minutes < USER_NOTICE_MIN_DURATION_MINUTES ||
      minutes > USER_NOTICE_MAX_DURATION_MINUTES ||
      minutes % USER_NOTICE_DURATION_STEP_MINUTES !== 0
    ) {
      return null;
    }
    return minutes;
  }

  /** @param {unknown} value */
  function formatQuotaExpiryTitle(value) {
    const time = dateValue(value);
    if (!time) return '';
    const remaining = time - Date.now();
    if (remaining <= 0) return formatShanghaiDateTime(value) + '，已到期';
    const hours = Math.ceil(remaining / 3600000);
    return (
      formatShanghaiDateTime(value) +
      '，' +
      (hours < 24 ? '剩余 ' + hours + ' 小时' : '剩余 ' + Math.ceil(hours / 24) + ' 天')
    );
  }

  /** @param {unknown} value */
  function formatBytes(value) {
    const bytes = Math.max(0, Number(value) || 0);
    if (bytes < 1024) return Math.round(bytes) + ' B';
    if (bytes < 1048576) return (bytes / 1024).toFixed(1) + ' KB';
    if (bytes < GIB) return (bytes / 1048576).toFixed(1) + ' MB';
    if (bytes < GIB * 1024) return (bytes / GIB).toFixed(2) + ' GB';
    return (bytes / (GIB * 1024)).toFixed(2) + ' TB';
  }

  /** @param {unknown} value */
  function formatCompactBytes(value) {
    const bytes = Math.max(0, Number(value) || 0);
    if (bytes < 1024) return Math.round(bytes) + ' B';
    if (bytes < 1048576) return Math.round(bytes / 1024) + ' KB';
    if (bytes < GIB) return Math.round(bytes / 1048576) + ' MB';
    if (bytes < GIB * 1024) return (bytes / GIB).toFixed(bytes < GIB * 10 ? 1 : 0) + ' GB';
    return (bytes / (GIB * 1024)).toFixed(1) + ' TB';
  }

  /** @param {number} bytes */
  function formatQuotaLimit(bytes) {
    const gb = bytes / GIB;
    return (Number.isInteger(gb) ? gb.toFixed(0) : gb.toFixed(2)) + ' GB';
  }

  /** @param {number} bytes */
  function formatEditableGb(bytes) {
    const value = bytes / GIB;
    return String(value);
  }

  /** @param {unknown} value */
  function formatPercent(value) {
    const percent = Number.isFinite(Number(value)) ? Math.max(0, Number(value)) : 0;
    if (percent > 999.9) return '>999%';
    if (percent > 100 && percent < 100.1) return '>100%';
    if (percent > 0 && percent < 0.1) return '<0.1%';
    return percent.toFixed(1) + '%';
  }

  /** @param {unknown} value */
  function formatTime(value) {
    const parts = getShanghaiParts(dateValue(value));
    if (!parts) return '—';
    return (
      parts.year + '/' + parts.month + '/' + parts.day + ' ' + parts.hour + ':' + parts.minute + ':' + parts.second
    );
  }

  /** @param {unknown} value */
  function formatAppVersion(value) {
    const version = typeof value === 'string' ? value.trim() : '';
    if (!version) return '未上报';
    return /^v/i.test(version) ? version : 'v' + version;
  }

  /** @param {unknown} value */
  function formatShortTime(value) {
    const parts = getShanghaiParts(dateValue(value));
    if (!parts) return '—';
    return parts.month + '/' + parts.day + ' ' + parts.hour + ':' + parts.minute;
  }

  function createRequestId() {
    if (window.crypto && typeof window.crypto.randomUUID === 'function') return window.crypto.randomUUID();
    const bytes = new Uint8Array(16);
    window.crypto.getRandomValues(bytes);
    bytes[6] = (bytes[6] & 15) | 64;
    bytes[8] = (bytes[8] & 63) | 128;
    const hex = Array.from(bytes)
      .map((value) => value.toString(16).padStart(2, '0'))
      .join('');
    return (
      hex.slice(0, 8) + '-' + hex.slice(8, 12) + '-' + hex.slice(12, 16) + '-' + hex.slice(16, 20) + '-' + hex.slice(20)
    );
  }

  /** @param {string} name */
  function createSvgIcon(name) {
    const allowed = new Set(['chevron-left', 'chevron-right']);
    const safeName = allowed.has(name) ? name : 'chevron-right';
    const icon = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
    const use = document.createElementNS('http://www.w3.org/2000/svg', 'use');
    icon.setAttribute('class', 'icon icon-sm');
    icon.setAttribute('aria-hidden', 'true');
    use.setAttribute('href', '#icon-' + safeName);
    icon.appendChild(use);
    return icon;
  }

  /**
   * @param {Element} parent
   * @param {'g' | 'line' | 'text' | 'path' | 'circle'} tagName
   * @param {Record<string, string | number>} [attributes]
   * @param {string | number} [text]
   */
  function appendSvgElement(parent, tagName, attributes, text) {
    const allowedTags = new Set(['g', 'line', 'text', 'path', 'circle']);
    const allowedAttributes = new Set(['class', 'x', 'y', 'x1', 'y1', 'x2', 'y2', 'cx', 'cy', 'r', 'd', 'text-anchor']);
    if (!allowedTags.has(tagName)) throw new Error('不支持的图表元素');
    const element = document.createElementNS('http://www.w3.org/2000/svg', tagName);
    Object.entries(attributes || {}).forEach(([name, value]) => {
      if (allowedAttributes.has(name)) element.setAttribute(name, String(value));
    });
    if (text !== undefined) element.textContent = String(text);
    parent.appendChild(element);
    return element;
  }

  /**
   * @param {string} className
   * @param {string} text
   * @returns {HTMLButtonElement}
   */
  function createButtonElement(className, text) {
    const button = document.createElement('button');
    button.type = 'button';
    if (className) button.className = className;
    button.textContent = text;
    return button;
  }

  /**
   * @param {'button' | 'i' | 'option' | 'p' | 'span' | 'strong'} tagName
   * @param {string} [className]
   * @param {string | number} [text]
   * @returns {HTMLElement}
   */
  function createTextElement(tagName, className, text) {
    const allowedTags = new Set(['button', 'i', 'option', 'p', 'span', 'strong']);
    if (!allowedTags.has(tagName)) throw new Error('不支持的界面元素');
    const element = document.createElement(tagName);
    if (className) element.className = className;
    if (text !== undefined) element.textContent = String(text);
    return element;
  }

  /**
   * @param {HTMLTableRowElement} row
   * @param {string | number} [text]
   * @param {string} [className]
   * @param {string} [title]
   */
  function appendTableCell(row, text, className, title) {
    const cell = document.createElement('td');
    if (className) cell.className = className;
    if (title) cell.title = String(title);
    if (text !== undefined) cell.textContent = String(text);
    row.appendChild(cell);
    return cell;
  }

  /** @param {HTMLTableSectionElement} body @param {string} message */
  function showEmptyTable(body, message) {
    const table = body.closest('table');
    if (!table) return;
    const caption = table.createCaption();
    caption.className = 'empty-cell';
    caption.textContent = message;
  }

  /** @param {number} percent */
  function createBarTrack(percent) {
    const track = createTextElement('span', 'bar-track');
    const fill = createTextElement('span', 'bar-fill');
    fill.style.width = Math.max(0, Math.min(100, Number(percent) || 0)) + '%';
    track.appendChild(fill);
    return track;
  }

  /**
   * @param {unknown} value
   * @returns {Record<string, unknown> | null}
   */
  function asRecord(value) {
    return value && typeof value === 'object' && !Array.isArray(value)
      ? /** @type {Record<string, unknown>} */ (value)
      : null;
  }

  /**
   * @param {string} text
   * @returns {Record<string, unknown> | null}
   */
  function parseJson(text) {
    if (!text) return null;
    try {
      return asRecord(JSON.parse(text));
    } catch {
      return null;
    }
  }

  /**
   * @param {unknown} value
   * @returns {value is ViewName}
   */
  function isViewName(value) {
    return value === 'overview' || value === 'users' || value === 'config' || value === 'anomalies';
  }

  /**
   * @param {unknown} value
   * @returns {value is TrendRange}
   */
  function isTrendRange(value) {
    return value === 'hour' || value === 'day' || value === 'month';
  }

  /**
   * @param {unknown} value
   * @returns {value is UserSortKey}
   */
  function isUserSortKey(value) {
    return (
      value === 'totalBytes' ||
      value === 'lastSeenAt' ||
      value === 'name' ||
      value === 'subscriptionState' ||
      value === 'devices' ||
      value === 'uploadBytes' ||
      value === 'downloadBytes' ||
      value === 'anomalies'
    );
  }

  /**
   * @param {unknown} value
   * @returns {value is AnomalySortKey}
   */
  function isAnomalySortKey(value) {
    return value === 'createdAt' || value === 'uploadBytes' || value === 'downloadBytes';
  }

  /**
   * @param {unknown} error
   * @returns {error is AdminApiError}
   */
  function isApiError(error) {
    return error instanceof Error;
  }

  /**
   * @param {unknown} error
   * @returns {boolean}
   */
  function isAuthError(error) {
    return isApiError(error) && (error.status === 401 || error.status === 403);
  }

  /** @returns {AdminApiError} */
  function createSessionLockedError() {
    const error = /** @type {AdminApiError} */ (new Error('会话已锁定，请重新输入管理令牌'));
    error.sessionLocked = true;
    return error;
  }

  /**
   * @param {unknown} error
   * @returns {boolean}
   */
  function isSessionLockedError(error) {
    return isApiError(error) && error.sessionLocked === true;
  }

  /**
   * @param {number} status
   * @param {Record<string, unknown> | null} data
   */
  function formatApiError(status, data) {
    const error = data && data.error ? String(data.error) : '';
    if (status === 403) return error === 'admin disabled' ? '后台未启用管理' : '管理令牌不正确';
    if (status === 401) return '认证无效';
    if (error === 'subscription requires review') return '请先修复订阅地址';
    if (status === 409) {
      if (error === 'config conflict') return '用户配置存在冲突';
      if (error === 'merge state changed') return '合并状态已变化，已刷新预览，请确认后重试';
      if (error === 'merge request conflict') return '本次合并请求已变化，已刷新预览';
      if (error === 'user already merged') return '该用户已被合并，请刷新列表';
      if (error === 'name conflict') return '用户名已被其他用户使用';
      if (error === 'profile request conflict') return '本次用户名修改与已提交内容冲突';
      if (error === 'notice state changed') return '通知状态已变化，请刷新后重试';
      return '当前数据已变化，请刷新后重试';
    }
    if (status === 429) return '请求太频繁';
    if (status === 400) {
      if (error === 'invalid subscription url') return '请填写有效的公网 HTTPS 订阅地址';
      if (error === 'invalid traffic limit') return '套餐额度无效';
      if (error === 'invalid traffic period start') return '开始时间无效';
      if (error === 'invalid traffic period') return '开始时间必须早于到期时间';
      if (error === 'invalid traffic expiry') return '流量到期时间无效';
      if (error === 'invalid traffic trend range') return '趋势范围无效';
      if (error === 'invalid name') return '用户名无效';
      if (error === 'invalid notice message') return '通知内容无效';
      if (error === 'invalid notice expiry') return '通知到期时间无效';
      if (error === 'invalid notice tone') return '通知级别无效';
      if (error === 'invalid notice users') return '请选择要发送的用户';
      if (error === 'too many notice users') return '一次最多发给 ' + USER_NOTICE_BROADCAST_MAX_USERS + ' 人';
      if (error === 'unknown user') return '有用户已不存在，请刷新后重试';
      return '请求内容有误';
    }
    if (status === 404) return '接口不存在';
    if (status >= 500) return '后台暂时不可用';
    return '请求失败';
  }

  /** @param {unknown} error */
  function formatAdminError(error) {
    return error instanceof Error && error.message ? error.message : '无法加载';
  }

  bindLink('global');
  bindLink('user');
  setView('overview');
})();
