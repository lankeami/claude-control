document.addEventListener('alpine:init', () => {
  Alpine.data('app', () => ({
    // Auth state
    apiKey: localStorage.getItem('apiKey') || '',
    authenticated: false,
    loginKey: '',
    loginError: '',
    loginLoading: false,

    // Data state
    sessions: [],
    sessionFilter: '',
    prompts: [],
    selectedSessionId: null,
    chatMessages: [],
    chatLoading: false,
    showJumpToBottom: false,
    editingSessionName: null,
    editingNameValue: '',
    responseText: '',
    responseSending: false,
    connected: true,
    // Usage / rate limit state
    usageData: null,
    usageError: false,
    showCostDetails: false,

    // SSE
    eventSource: null,
    sseFailCount: 0,
    pollInterval: null,

    // Unified input (replaces old instructionText)
    inputText: '',
    inputSending: false,
    inputSuccess: false,

    // Browser notifications
    prevActivityStates: {},

    selectedModel: localStorage.getItem('claude-controller-model') || '',

    // Managed session state
    showNewSessionModal: false,
    pendingPermission: null,
    pendingQuestion: null,
    pendingQuestionOtherTexts: {},
    newSessionCWD: '',
    sessionConflict: { open: false, cwd: '', name: '' },
    sessionSSE: null,
    sseReconnectAttempts: 0,
    sseReconnectTimer: null,

    // Directory browser state
    browsePath: '',
    browseEntries: [],
    browseLoading: false,
    browseFilter: '',
    browseConfirmed: false,
    newProjectName: '',
    newProjectError: '',
    newProjectCreating: false,
    showNewFolderInput: false,
    recentDirs: [],
    dirSearch: '',
    dirSearchResults: [],
    dirSearchLoading: false,
    dirSearchActive: false,
    newSessionAgent: 'claude',

    // Resume picker state
    showResumePicker: false,
    resumableSessions: [],
    resumeLoading: false,

    // File browser state
    sessionFiles: [],
    fileTreeData: [],
    gitInfo: null,

    // Standalone file browser panel state
    fbPanelOpen: false,
    fbPath: '',
    fbEntries: [],
    fbParent: '',
    fbLoading: false,
    fbError: '',
    fbShowHidden: false,
    fbFileContent: '',
    fbFileLoading: false,
    fbFilePath: '',
    fbFileBinary: false,
    fbFileTruncated: false,
    fbFileSize: 0,
    fbFileModified: '',
    fbFilter: '',

    // Issues provider tabs
    issuesProvider: 'github', // 'github' | 'jira' | 'asana' | 'google_tasks'

    // GitHub Issues state
    githubRepo: null,
    githubIssues: [],
    _githubIssuesAll: [],
    githubIssuesState: 'open',
    githubIssuesSearch: '',
    githubIssuesLimit: 10,
    githubIssuesHasMore: false,
    githubIssuesLoading: false,
    githubIssuesError: null,
    issuesExpanded: false,
    selectedIssue: null,
    selectedIssueLoading: false,
    _searchIssuesTimer: null,
    issueLinkedPRs: {},  // map of issueNumber -> [{number, title, state, is_draft, branch}]
    issueComments: [],
    issueCommentsLoading: false,
    issueCommentsExpanded: true,

    // GitHub Pull Requests state
    githubPulls: [],
    _githubPullsAll: [],
    githubPullsState: 'open',
    githubPullsSearch: '',
    githubPullsLimit: 10,
    githubPullsHasMore: false,
    githubPullsLoading: false,
    githubPullsError: null,
    pullsExpanded: false,
    selectedPull: null,
    selectedPullLoading: false,
    _searchPullsTimer: null,

    // Skills state
    skills: [],
    skillsExpanded: false,
    skillsLoading: false,
    skillsError: null,
    skillsFilter: 'all',
    // Make targets state
    makeTargets: [],
    makeTargetsExpanded: false,
    makeTargetsLoading: false,
    makeTargetsError: null,
    makeTargetsTextFilter: '',
    // Per-section right-sidebar text filters (independent of each other)
    filesTextFilter: '',
    skillsTextFilter: '',

    viewerFile: null,
    viewerMode: 'diff',
    viewerDiffs: [],
    viewerDiffHtml: '',
    viewerContent: '',
    viewerLoading: false,
    viewerBinary: false,
    viewerTruncated: false,
    fileContentCache: {},
    viewerFullHtml: '',
    viewerFileType: '',
    renderedContentCache: {},

    // Scheduled tasks state
    scheduledTasks: [],
    selectedTask: null,
    taskRuns: [],
    taskModalOpen: false,
    editingTask: null,
    taskForm: { name: '', task_type: 'shell', command: '', working_directory: '', cron_expression: '', session_id: '', model: '' },
    taskFormErrors: '',
    taskLoading: false,
    taskRunsLoading: false,
    tasksExpanded: false,

    // Mod bar / pane state
    modState: { panels: {}, visible: false },
    modPaneOpen: false,
    modPaneWidth: 320,

    // Workflows state
    workflows: [],
    workflowModalOpen: false,
    editingWorkflow: null,
    workflowForm: { name: '', description: '', steps: [] },
    workflowFormErrors: '',
    workflowLoading: false,
    workflowRuns: [],
    activeWorkflowRun: null,
    workflowRunSSE: null,
    workflowRunSteps: [],
    workflowsExpanded: false,

    // Claude Workflow tool runs (autoship pipelines etc.) — live snapshots
    // pushed on the per-session SSE stream, keyed by run_id. Distinct from
    // the prompt-workflow engine state above.
    toolWorkflowRuns: [],
    agentInterrupt: {},
    agentDetail: {},
    selectedToolWorkflowRunId: null,

    // Pipeline runs state
    pipelineRuns: [],
    pipelineRunsExpanded: true,
    selectedPipelineRun: null,
    pipelineRunItems: [],
    pipelineRunPollTimer: null,
    pipelineRunDetailPollTimer: null,

    // Toast
    showToast: false,
    toastMessage: '',
    toastTimer: null,
    toastType: 'info',

    // Settings state
    showSettingsModal: false,
    settingsFirstRun: false,
    settingsForm: { port: '', ngrok_authtoken: '', claude_bin: '', claude_args: '', claude_env: '', compact_every_n_continues: '', usage_limit_5hr: '', usage_limit_7day: '', default_session_budget: '', github_token: '', jira_url: '', jira_token: '', jira_email: '', asana_token: '', google_tasks_token: '', shortcuts: [] },
    settingsError: '',
    settingsSaving: false,
    settingsRestartRequired: false,
    serverRestarting: false,

    // Shortcuts state
    shortcuts: [],
    showShortcutPicker: false,
    promptCaret: null, // { pos, text } snapshot of the textarea caret (blur / last insert) for insert-mode shortcuts
    shortcutDragIdx: null,
    shortcutDragOverIdx: null,
    shortcutDragFromHandle: false,
    settingsActiveTab: 'server',
    settingsOriginal: null,

    // Usage tracking
    lastTurnThreshold: 0,
    lastThresholdSessionId: null,
    continuationCount: 0,
    isCompacting: false,

    // Image upload state
    pendingImages: [],   // [{id, preview, filename}]
    imageUploading: false,

    // Shell mode
    shellMode: false,
    shellBackground: false,
    activeShellId: null,

    // Voice chat mode
    voiceChatActive: false,
    voiceChatSupported: false,
    speechRecognition: null,
    isListening: false,
    interimTranscript: '',
    ttsQueue: [],
    ttsSpeaking: false,

    // Slash commands
    slashCommands: [],
    slashCommandsLoaded: false,
    showSlashMenu: false,
    slashFilter: '',
    slashSelectedIndex: 0,
    sessionCost: null,
    sessionModel: null,
    statusLineConfig: {
      model: true,
      cost: true,
      context: false,
      turns: false,
      activity: false,
      cwd: false,
    },

    // Activity Status Pills
    stalenessTimer: null,
    heartbeatTimer: null,
    lastEventTime: null,

    // Agent View
    agentInvocations: [],
    agentViewOpen: false,
    currentPillStart: null,

    // Sidebar collapse/resize state
    leftCollapsed: false,
    rightCollapsed: false,
    leftWidth: null,
    rightWidth: null,
    viewerWidth: null,
    _resizing: null,
    _resizeStartX: 0,
    _resizeStartWidth: 0,

    // Mobile menu state
    mobileMenuOpen: false,
    mobileTab: 'sessions',
    mobileOverlay: null, // null | 'file' | 'issue'

    isMobile() {
      return window.innerWidth <= 768;
    },

    startResize(e, side) {
      e.preventDefault();
      const handle = e.target.closest('.resize-handle');
      if (handle) handle.classList.add('active');
      this._resizing = side;
      this._resizeStartX = e.clientX;
      if (side === 'left') {
        const sidebar = document.querySelector('.sidebar');
        this._resizeStartWidth = sidebar.offsetWidth;
      } else if (side === 'right') {
        const sidebar = document.querySelector('.file-tree-sidebar');
        this._resizeStartWidth = sidebar.offsetWidth;
      } else if (side === 'viewer') {
        const viewer = document.querySelector('.file-viewer-column');
        this._resizeStartWidth = viewer.offsetWidth;
      }
      const onMove = (ev) => {
        if (!this._resizing) return;
        const delta = ev.clientX - this._resizeStartX;
        let newWidth;
        if (this._resizing === 'left') {
          newWidth = this._resizeStartWidth + delta;
        } else {
          newWidth = this._resizeStartWidth - delta;
        }
        newWidth = Math.max(200, Math.min(900, newWidth));
        if (this._resizing === 'left') {
          this.leftWidth = newWidth;
        } else if (this._resizing === 'right') {
          this.rightWidth = newWidth;
        } else if (this._resizing === 'viewer') {
          this.viewerWidth = newWidth;
        }
      };
      const onUp = () => {
        document.querySelectorAll('.resize-handle.active').forEach(h => h.classList.remove('active'));
        this._resizing = null;
        document.removeEventListener('mousemove', onMove);
        document.removeEventListener('mouseup', onUp);
      };
      document.addEventListener('mousemove', onMove);
      document.addEventListener('mouseup', onUp);
    },

    async init() {
      window._ccOpenFile = (path) => this.openFileViewer(path);
      // On mobile the document scrolls (chat-area grows to content height),
      // so the jump-to-bottom button tracks window scroll there.
      window.addEventListener('scroll', () => this.updateJumpToBottom(), { passive: true });
      // Virtual keyboard fix: track visual viewport height so the layout
      // shrinks when the keyboard opens (iOS Safari ignores
      // interactive-widget, so we need the JS fallback).  This covers
      // phones AND iPads — the keyboard pushes the viewport on both.
      if (window.visualViewport) {
        // Issue #391: the viewport handler must never fight the browser's
        // caret-into-view scrolling.  On phones, iOS pans the visual
        // viewport (offsetTop > 0) on focus and on every keystroke that
        // moves the caret; forcing window.scrollTo(0, 0) in response fires
        // another visualViewport 'scroll', iOS pans back, and the page
        // rapidly jitters up and down.  See docs/virtual-keyboard-scroll.md.
        const isTextInput = (el) => !!el && (el.tagName === 'TEXTAREA' || el.tagName === 'INPUT' || el.isContentEditable === true);
        // Phones (<= 768px) always let the browser keep the caret visible;
        // only container layouts (tablet/desktop) reset the scroll position,
        // and only when no text input is focused (#389 iPad gap fix).
        const isContainerLayout = () => !window.matchMedia('(max-width: 768px)').matches;
        // Every listener below goes through scheduleViewportUpdate, so a
        // resize/scroll event fired synchronously by the writes in
        // updateViewport only schedules the next frame; it cannot re-enter.
        const updateViewport = () => {
          const vvHeight = window.visualViewport.height;
          const fullHeight = window.innerHeight;
          // When the keyboard is fully dismissed (visualViewport height matches
          // the full window height), remove --app-height so the CSS fallback
          // 100dvh takes over.  A stale pixel value would cause layout issues
          // on device rotation or window resize.
          if (Math.abs(vvHeight - fullHeight) < 1) {
            document.documentElement.style.removeProperty('--app-height');
            document.documentElement.style.removeProperty('--viewport-offset-top');
          } else {
            document.documentElement.style.setProperty('--app-height', `${vvHeight}px`);
            document.documentElement.style.setProperty('--viewport-offset-top', `${window.visualViewport.offsetTop}px`);
          }
          // Container layouts (iPad/desktop): once no text input is
          // focused, clear any leftover pan or document scroll so no empty
          // gap remains above the UI (#389).  Never while a text input is
          // focused (Safari pans to reveal the caret and will pan again on
          // the next keystroke) and never on phones (#391).
          if (isContainerLayout()) {
            if (!isTextInput(document.activeElement)) {
              if (window.visualViewport.offsetTop > 0 || document.scrollingElement.scrollTop !== 0) {
                window.scrollTo(0, 0);
              }
            } else if (document.scrollingElement.scrollTop !== 0) {
              // Keyboard open with the input focused: iPadOS may scroll
              // the document behind the keyboard, pushing the fixed-height
              // UI up and leaving a gap (#388).  Reset only the document
              // scroll; the visual-viewport caret pan is left alone (#391).
              document.scrollingElement.scrollTop = 0;
            }
          }
        };
        // Coalesce bursts of resize/scroll events (one per keystroke or
        // animation frame while the keyboard slides in) into a single
        // update per frame, so our own writes cannot retrigger a cascade.
        const raf = window.requestAnimationFrame
          ? (fn) => window.requestAnimationFrame(fn)
          : (fn) => setTimeout(fn, 16);
        let frameScheduled = false;
        const scheduleViewportUpdate = () => {
          if (frameScheduled) return;
          frameScheduled = true;
          raf(() => {
            frameScheduled = false;
            updateViewport();
          });
        };
        // iOS fires 'scroll' on visualViewport when the keyboard pushes
        // the viewport, not just 'resize', so listen to both.
        window.visualViewport.addEventListener('resize', scheduleViewportUpdate);
        window.visualViewport.addEventListener('scroll', scheduleViewportUpdate);
        // Handle iPad rotation while keyboard is open — the viewport
        // dimensions change and we need to recalculate immediately.
        window.addEventListener('orientationchange', () => {
          // Small delay: iOS updates innerHeight after the event fires.
          setTimeout(scheduleViewportUpdate, 100);
        });
        // iOS Safari sometimes delays the visualViewport resize event
        // after the keyboard closes.  Listening for blur on the document
        // catches when the user taps away from any input, ensuring we
        // call updateViewport promptly to reset the layout.
        document.addEventListener('blur', (e) => {
          if (isTextInput(e.target)) {
            // Small delay so iOS has time to close the keyboard and
            // update visualViewport dimensions before we read them.
            setTimeout(scheduleViewportUpdate, 150);
          }
        }, true);
        updateViewport();
      }
      // Fallback: on touch devices without visualViewport support, still
      // prevent the document from scrolling on mobile-width screens.
      if (!window.visualViewport && window.matchMedia('(max-width: 768px)').matches) {
        window.addEventListener('scroll', () => {
          if (document.scrollingElement.scrollTop !== 0) {
            document.scrollingElement.scrollTop = 0;
          }
        });
      }
      // Detect Web Speech API support
      this.voiceChatSupported = !!(window.SpeechRecognition || window.webkitSpeechRecognition) && !!window.speechSynthesis;
      // Load status line config from localStorage
      try {
        const saved = localStorage.getItem('statusLineConfig');
        if (saved) {
          const parsed = JSON.parse(saved);
          this.statusLineConfig = { ...this.statusLineConfig, ...parsed };
        }
      } catch (e) { /* ignore corrupt localStorage */ }
      if (this.apiKey) {
        await this.tryConnect(this.apiKey);
        await this.loadScheduledTasks();
        await this.loadWorkflows();
        await this.loadPipelineRuns();
        await this.checkSettingsFirstRun();
        this.loadShortcuts();
        // Cost data is now pushed via SSE — no polling needed.
        // Initial fetch for immediate display before first SSE tick.
        this.fetchCostSummary();
        // Periodic staleness check for tool workflow runs (every 30s).
        // Marks runs as stale if no update received within 10 minutes.
        this._workflowStaleTimer = setInterval(() => this.checkWorkflowRunStaleness(), 30000);
      }
      this.$watch('mobileMenuOpen', (open) => {
        document.body.style.overflow = open ? 'hidden' : '';
      });
      // Option selector: handle clicks on detected option buttons (rendered via x-html)
      document.addEventListener('click', (e) => {
        const btn = e.target.closest('[data-option-send]');
        if (!btn) return;
        this.inputText = btn.dataset.optionSend;
        this.$nextTick(() => this.handleInput());
      });
    },

    // Auth
    async login() {
      this.loginError = '';
      this.loginLoading = true;
      const ok = await this.tryConnect(this.loginKey);
      this.loginLoading = false;
      if (!ok) {
        this.loginError = 'Invalid API key or server unreachable';
      }
    },

    async tryConnect(key) {
      try {
        const resp = await fetch('/api/status', {
          headers: { 'Authorization': `Bearer ${key}` }
        });
        if (resp.ok) {
          this.apiKey = key;
          localStorage.setItem('apiKey', key);
          this.authenticated = true;
          this.startSSE();
          this.loadShortcuts();
          return true;
        }
      } catch (e) {}
      return false;
    },

    disconnect() {
      this.stopSSE();
      this.usageData = null;
      this.usageError = false;
      this.authenticated = false;
      this.apiKey = '';
      this.loginKey = '';
      localStorage.removeItem('apiKey');
      this.sessions = [];
      this.prompts = [];
    },

    // SSE
    startSSE() {
      this.stopSSE();
      this.sseFailCount = 0;
      const url = `/api/events?token=${encodeURIComponent(this.apiKey)}`;
      this.eventSource = new EventSource(url);

      this.eventSource.addEventListener('update', (e) => {
        try {
          const data = JSON.parse(e.data);
          const hadPending = this.currentPendingPrompt;
          this.sessions = data.sessions || [];
          this.prompts = data.prompts || [];
          // Check turn count thresholds for toast warnings
          if (this.selectedSessionId) {
            const sess = (data.sessions || []).find(s => s.id === this.selectedSessionId);
            if (sess && sess.mode === 'managed' && sess.max_turns > 0) {
              const pct = (sess.turn_count / sess.max_turns) * 100;
              // Reset threshold tracker on session change or turn reset
              if (this.lastThresholdSessionId !== sess.id) {
                this.lastTurnThreshold = 0;
                this.lastThresholdSessionId = sess.id;
              }
              if (sess.turn_count === 0 && this.lastTurnThreshold > 0) {
                this.lastTurnThreshold = 0;
              }
              // Fire toasts at threshold crossings
              if (pct >= 100 && this.lastTurnThreshold < 100) {
                this.toast(`Turn limit reached (${sess.turn_count}/${sess.max_turns}) — auto-continuing if enabled`, 8000, 'info');
                this.lastTurnThreshold = 100;
              } else if (pct >= 90 && this.lastTurnThreshold < 90) {
                this.toast(`Turn limit critical (${sess.turn_count}/${sess.max_turns}) \u2014 session will be interrupted soon`, 6000, 'error');
                this.lastTurnThreshold = 90;
              } else if (pct >= 80 && this.lastTurnThreshold < 80) {
                this.toast(`Turn limit warning (${sess.turn_count}/${sess.max_turns}) \u2014 approaching session limit`, 6000, 'warning');
                this.lastTurnThreshold = 80;
              }
            }
          }
          // Update cost data from SSE payload (eliminates cost polling)
          if (data.cost_summary) {
            this.usageData = data.cost_summary;
            this.usageError = false;
          }
          this.connected = true;
          this.sseFailCount = 0;
          this.checkActivityStateNotifications(data.sessions || []);
          if (!hadPending && this.currentPendingPrompt) {
            this.toast('Respond here or in the CLI \u2014 one per turn, not both.');
          }
          // Auto-select first session if none selected
          if (!this.selectedSessionId && this.sessions.length > 0) {
            this.selectSession(this.sessions[0].id);
          } else if (this.selectedSessionId) {
            const sess = this.sessions.find(s => s.id === this.selectedSessionId);
            if (sess && sess.mode === 'managed') {
              // Don't refetch managed messages on every SSE tick — they stream via per-session SSE
            } else {
              this.fetchTranscript(this.selectedSessionId);
            }
          }
        } catch (err) {}
      });

      this.eventSource.onerror = () => {
        this.connected = false;
        this.sseFailCount++;
        if (this.sseFailCount >= 3) {
          this.stopSSE();
          // Delay before falling back to polling to avoid hammering
          // a rate-limited server immediately after SSE failure.
          setTimeout(() => {
            if (!this.eventSource && this.authenticated) {
              this.startPolling();
            }
          }, 2000);
        }
      };
    },

    stopSSE() {
      if (this.eventSource) {
        this.eventSource.close();
        this.eventSource = null;
      }
      this.stopPolling();
    },

    // Polling fallback
    pollBackoffMs: 5000,
    startPolling() {
      this.stopPolling();
      this.pollBackoffMs = 5000;
      this.pollInterval = setInterval(() => this.pollState(), 5000);
      this.pollState();
    },

    stopPolling() {
      if (this.pollInterval) {
        clearInterval(this.pollInterval);
        this.pollInterval = null;
      }
      this.pollBackoffMs = 5000;
    },

    async pollState() {
      try {
        const headers = { 'Authorization': `Bearer ${this.apiKey}` };
        const [sessResp, promptResp] = await Promise.all([
          fetch('/api/sessions', { headers }),
          fetch('/api/prompts', { headers })
        ]);
        if (sessResp.status === 401 || promptResp.status === 401) {
          this.disconnect();
          return;
        }
        // On 429, back off: double the interval up to 60s
        if (sessResp.status === 429 || promptResp.status === 429) {
          this.pollBackoffMs = Math.min(this.pollBackoffMs * 2, 60000);
          if (this.pollInterval) {
            clearInterval(this.pollInterval);
            this.pollInterval = setInterval(() => this.pollState(), this.pollBackoffMs);
          }
          return;
        }
        // Success — reset backoff to normal
        if (this.pollBackoffMs > 5000 && this.pollInterval) {
          this.pollBackoffMs = 5000;
          clearInterval(this.pollInterval);
          this.pollInterval = setInterval(() => this.pollState(), 5000);
        }
        const sessions = await sessResp.json();
        this.sessions = sessions;
        this.prompts = await promptResp.json();
        this.connected = true;
        this.loadScheduledTasks();
        this.checkActivityStateNotifications(sessions);
      } catch (e) {
        this.connected = false;
      }
    },

    async fetchTranscript(sessionId, forceScroll = false) {
      if (!sessionId) {
        this.chatMessages = [];
        return;
      }
      this.chatLoading = true;
      try {
        const resp = await fetch(`/api/sessions/${sessionId}/transcript`, {
          headers: { 'Authorization': `Bearer ${this.apiKey}` }
        });
        if (resp.status === 401) { this.disconnect(); return; }
        if (resp.ok) {
          const messages = await resp.json();
          // Append answered prompt responses not yet in the transcript
          // so all tabs see the user's reply immediately
          const answeredPrompts = this.prompts.filter(p =>
            p.session_id === sessionId &&
            p.status === 'answered' &&
            p.response
          );
          for (const p of answeredPrompts) {
            const responseText = p.response.trim();
            if (!responseText) continue;
            // Check if this response already appears as a recent user message
            const lastUserMsgs = messages.filter(m => m.role === 'user').slice(-3);
            const alreadyVisible = lastUserMsgs.some(m =>
              m.content.trim() === responseText
            );
            if (!alreadyVisible) {
              messages.push({
                role: 'user',
                content: responseText,
                timestamp: p.answered_at || p.created_at,
                msg_type: 'text'
              });
            }
          }
          const hadMessages = this.chatMessages.length;
          const hasNewMessages = messages.length > hadMessages;
          this.chatMessages = messages;
          this.$nextTick(() => this.scrollToBottom(forceScroll || hasNewMessages));
        }
      } catch (e) {}
      this.chatLoading = false;
    },

    scrollToBottom(force = false) {
      const el = document.getElementById('chat-area');
      if (!el) return;
      // Only auto-scroll if user is already near the bottom (within 150px)
      const isNearBottom = (el.scrollHeight - el.scrollTop - el.clientHeight) < 150;
      if (force || isNearBottom) {
        el.scrollTop = el.scrollHeight;
      }
      this.updateJumpToBottom();
    },

    updateJumpToBottom() {
      if (!window._ccPickScroller || !window._ccShouldShowJumpToBottom) return;
      const scroller = window._ccPickScroller(
        document.getElementById('chat-area'), document.scrollingElement);
      this.showJumpToBottom = window._ccShouldShowJumpToBottom(scroller);
    },

    jumpToBottom() {
      if (!window._ccPickScroller) return;
      const scroller = window._ccPickScroller(
        document.getElementById('chat-area'), document.scrollingElement);
      if (!scroller) return;
      if (scroller === document.scrollingElement) {
        window.scrollTo({ top: scroller.scrollHeight, behavior: 'smooth' });
      } else {
        scroller.scrollTo({ top: scroller.scrollHeight, behavior: 'smooth' });
      }
    },

    toast(msg, duration = 4000, type = 'info') {
      this.toastMessage = msg;
      this.toastType = type;
      this.showToast = true;
      if (this.toastTimer) clearTimeout(this.toastTimer);
      this.toastTimer = setTimeout(() => { this.showToast = false; }, duration);
    },

    async checkSettingsFirstRun() {
      try {
        const res = await fetch('/api/settings/exists', {
          headers: { 'Authorization': 'Bearer ' + this.apiKey }
        });
        if (!res.ok) return;
        const data = await res.json();
        if (!data.exists) {
          this.settingsFirstRun = true;
          this.showSettingsModal = true;
        }
      } catch (e) {}
    },

    async openSettingsModal() {
      this.settingsError = '';
      this.settingsFirstRun = false;
      this.settingsActiveTab = 'server';
      try {
        const res = await fetch('/api/settings', {
          headers: { 'Authorization': 'Bearer ' + this.apiKey }
        });
        if (!res.ok) throw new Error(await res.text());
        const data = await res.json();
        this.settingsForm = {
          port: data.port || '',
          ngrok_authtoken: data.ngrok_authtoken || '',
          claude_bin: data.claude_bin || '',
          claude_args: data.claude_args || '',
          claude_env: data.claude_env || '',
          compact_every_n_continues: data.compact_every_n_continues || '',
          usage_limit_5hr: data.usage_limit_5hr || '',
          usage_limit_7day: data.usage_limit_7day || '',
          default_session_budget: data.default_session_budget || '',
          github_token: data.github_token || '',
          jira_url: data.jira_url || '',
          jira_token: data.jira_token || '',
          jira_email: data.jira_email || '',
          asana_token: data.asana_token || '',
          google_tasks_token: data.google_tasks_token || '',
          shortcuts: data.shortcuts || [],
        };
        this.settingsOriginal = JSON.parse(JSON.stringify(this.settingsForm));
      } catch (e) {
        this.settingsForm = { port: '', ngrok_authtoken: '', claude_bin: '', claude_args: '', claude_env: '', compact_every_n_continues: '', usage_limit_5hr: '', usage_limit_7day: '', default_session_budget: '', github_token: '', jira_url: '', jira_token: '', jira_email: '', asana_token: '', google_tasks_token: '', shortcuts: [] };
      }
      this.showSettingsModal = true;
    },

    settingsChangeCount() {
      if (!this.settingsOriginal) return 0;
      let count = 0;
      const keys = ['port', 'ngrok_authtoken', 'claude_bin', 'claude_args', 'claude_env', 'compact_every_n_continues', 'github_token', 'jira_url', 'jira_token', 'jira_email', 'asana_token', 'google_tasks_token'];
      for (const key of keys) {
        if (String(this.settingsForm[key] || '') !== String(this.settingsOriginal[key] || '')) count++;
      }
      if (JSON.stringify(this.settingsForm.shortcuts) !== JSON.stringify(this.settingsOriginal.shortcuts)) count++;
      return count;
    },

    isFieldChanged(fieldName) {
      if (!this.settingsOriginal) return false;
      return String(this.settingsForm[fieldName] || '') !== String(this.settingsOriginal[fieldName] || '');
    },

    async saveSettings() {
      this.settingsError = '';
      this.settingsSaving = true;
      try {
        const res = await fetch('/api/settings', {
          method: 'PUT',
          headers: { 'Authorization': 'Bearer ' + this.apiKey, 'Content-Type': 'application/json' },
          body: JSON.stringify(this.settingsForm)
        });
        if (!res.ok) {
          const errText = await res.text();
          this.settingsError = errText;
          this.settingsSaving = false;
          return;
        }
        const data = await res.json();
        if (data.restart_required) {
          this.settingsRestartRequired = true;
        }
        this.showSettingsModal = false;
        this.settingsFirstRun = false;
        this.toast('Settings saved');
        this.shortcuts = this.settingsForm.shortcuts || [];
      } catch (e) {
        this.settingsError = 'Error: ' + e.message;
      }
      this.settingsSaving = false;
    },

    getConfiguredProviders() {
      const providers = [];
      if (this.settingsForm.github_token) providers.push('github');
      if (this.settingsForm.jira_url && this.settingsForm.jira_token) providers.push('jira');
      if (this.settingsForm.asana_token) providers.push('asana');
      if (this.settingsForm.google_tasks_token) providers.push('google_tasks');
      return providers;
    },

    async loadShortcuts() {
      try {
        const res = await fetch('/api/settings', {
          headers: { 'Authorization': 'Bearer ' + this.apiKey }
        });
        if (!res.ok) return;
        const data = await res.json();
        this.shortcuts = data.shortcuts || [];
      } catch (e) {}
    },

    async restartServer() {
      if (!confirm('Restart the server? All sessions will be briefly disconnected.')) return;
      this.serverRestarting = true;
      try {
        const resp = await fetch('/api/restart', {
          method: 'POST',
          headers: { 'Authorization': `Bearer ${this.apiKey}` }
        });
        if (!resp.ok) {
          const text = await resp.text();
          this.toast(text || 'Restart failed', 4000, 'error');
          this.serverRestarting = false;
          return;
        }
        const data = await resp.json();
        this.showSettingsModal = false;
        this.toast('Server restarting...', 10000, 'info');
        this.pollForRestart(data.server_id);
      } catch (e) {
        this.showSettingsModal = false;
        this.toast('Server restarting...', 10000, 'info');
        this.pollForRestart(null);
      }
    },

    pollForRestart(oldServerID) {
      let attempts = 0;
      const maxAttempts = 60;
      const poll = setInterval(async () => {
        attempts++;
        try {
          const controller = new AbortController();
          const timeout = setTimeout(() => controller.abort(), 3000);
          const resp = await fetch('/api/status', {
            headers: { 'Authorization': `Bearer ${this.apiKey}` },
            signal: controller.signal
          });
          clearTimeout(timeout);
          if (resp.ok) {
            const data = await resp.json();
            // Wait until we see a DIFFERENT server_id (new process)
            if (oldServerID && data.server_id === oldServerID) return;
            clearInterval(poll);
            this.serverRestarting = false;
            this.toast('Server restarted successfully', 3000, 'info');
            this.startSSE();
            if (this.selectedSessionId) {
              this.startSessionSSE(this.selectedSessionId);
            }
          }
        } catch (e) {
          // Server still down, keep polling
        }
        if (attempts >= maxAttempts) {
          clearInterval(poll);
          this.serverRestarting = false;
          this.toast('Could not reconnect to server', 5000, 'error');
        }
      }, 1000);
    },

    // Browser notifications
    checkActivityStateNotifications(sessions) {
      if (!('Notification' in window)) return;
      for (const session of sessions) {
        if (session.mode !== 'managed') continue;
        const prev = this.prevActivityStates[session.id];
        const curr = session.activity_state;
        if (prev === 'working' && curr === 'waiting' && session.id !== this.selectedSessionId) {
          this.sendBrowserNotification(session);
        }
        this.prevActivityStates[session.id] = curr;
      }
    },

    async sendBrowserNotification(session) {
      if (Notification.permission !== 'granted') return;
      const sessionName = this.sessionName(session);
      let eventName = 'Claude is ready for your input';
      try {
        const res = await fetch(`/api/sessions/${session.id}/messages`, {
          headers: { 'Authorization': 'Bearer ' + this.apiKey }
        });
        if (res.ok) {
          const msgs = await res.json();
          const lastAssistant = [...(msgs || [])].reverse().find(m => m.role === 'assistant');
          if (lastAssistant && lastAssistant.content) {
            let text = lastAssistant.content;
            if (text.length > 120) text = text.substring(0, 117) + '...';
            eventName = text;
          }
        }
      } catch (e) {}
      const notification = new Notification('Claude Control', {
        body: `${sessionName}\n${eventName}`,
        icon: '/static/logo-bg.png',
        tag: session.id
      });
      notification.onclick = () => {
        window.focus();
        this.selectSession(session.id);
        notification.close();
      };
      setTimeout(() => notification.close(), 10000);
    },

    requestNotificationPermission() {
      if (!('Notification' in window)) return;
      if (Notification.permission === 'default') {
        Notification.requestPermission();
      }
    },

    // Computed
    get filteredPrompts() {
      let p = this.prompts;
      if (this.selectedSessionId) {
        p = p.filter(pr => pr.session_id === this.selectedSessionId);
      }
      // Pending first, then by created_at desc
      return p.sort((a, b) => {
        if (a.status === 'pending' && b.status !== 'pending') return -1;
        if (b.status === 'pending' && a.status !== 'pending') return 1;
        return new Date(b.created_at) - new Date(a.created_at);
      });
    },

    get filteredSessions() {
      if (!this.sessionFilter) return this.sessions;
      const q = this.sessionFilter.toLowerCase();
      return this.sessions.filter(s => this.sessionName(s).toLowerCase().includes(q));
    },

    get selectedSession() {
      return this.sessions.find(s => s.id === this.selectedSessionId);
    },

    get turnPercent() {
      const sess = this.selectedSession;
      if (!sess || sess.mode !== 'managed' || !sess.max_turns) return 0;
      return Math.min(100, Math.round((sess.turn_count / sess.max_turns) * 100));
    },

    async fetchCostSummary() {
      try {
        const sessionId = this.selectedSessionId;
        const queryString = sessionId ? `?sessionId=${encodeURIComponent(sessionId)}` : '';
        const resp = await fetch(`/api/cost-summary${queryString}`, {
          method: 'GET',
          headers: { 'Authorization': `Bearer ${this.apiKey}` }
        });
        if (!resp.ok) {
          this.usageData = null;
          this.usageError = true;
          return;
        }
        this.usageData = await resp.json();
        this.usageError = false;
      } catch (err) {
        this.usageData = null;
        this.usageError = true;
      }
    },

    usageBarColor(utilization) {
      if (utilization > 0.9) return '#e74c3c';
      if (utilization > 0.7) return '#f39c12';
      return '#16a34a';
    },

    turnBarColor() {
      const pct = this.turnPercent;
      if (pct >= 90) return '#ef4444';
      if (pct >= 80) return '#f59e0b';
      return 'var(--accent)';
    },

    modBarPanels() {
      return Object.values(this.modState.panels).filter(p => p.slot === 'bar');
    },

    modPanePanels() {
      return Object.values(this.modState.panels).filter(p => p.slot === 'pane');
    },

    modPaneStyle() {
      if (!this.modPaneOpen || this.modPanePanels().length === 0) return 'display:none';
      return `flex:0 0 ${this.modPaneWidth}px; border-left:1px solid var(--border); display:flex; flex-direction:column; overflow:hidden;`;
    },

    toggleModPane() {
      this.modPaneOpen = !this.modPaneOpen;
    },

    toggleStatusLineItem(key) {
      this.statusLineConfig[key] = !this.statusLineConfig[key];
      localStorage.setItem('statusLineConfig', JSON.stringify(this.statusLineConfig));
    },

    statusLineVisible() {
      const sess = this.currentSession;
      if (!sess || sess.mode !== 'managed') return false;
      return Object.values(this.statusLineConfig).some(v => v);
    },

    pendingCountFor(sessionId) {
      return this.prompts.filter(p =>
        p.status === 'pending' && p.type === 'prompt' &&
        (!sessionId || p.session_id === sessionId)
      ).length;
    },

    get totalPendingCount() {
      return this.pendingCountFor(null);
    },

    get currentPendingPrompt() {
      if (!this.selectedSessionId) return null;
      return this.prompts.find(p =>
        p.session_id === this.selectedSessionId &&
        p.status === 'pending' &&
        p.type === 'prompt'
      ) || null;
    },

    // Check if the pending prompt's hook has likely timed out (>2min old)
    get isPromptStale() {
      const p = this.currentPendingPrompt;
      if (!p) return false;
      const age = Date.now() - new Date(p.created_at).getTime();
      return age > 2 * 60 * 1000;
    },

    get currentSession() {
      if (!this.selectedSessionId) return null;
      return this.sessions.find(s => s.id === this.selectedSessionId) || null;
    },

    get visibleFileNodes() {
      // Logic lives in sidebar-section-filter.js (loaded as <script type="module">) for testability.
      if (this.filesTextFilter && typeof window._ccFilterFileTree === 'function') {
        return window._ccFilterFileTree(this.fileTreeData, this.filesTextFilter);
      }
      const nodes = [];
      const walk = (items) => {
        for (const node of items) {
          nodes.push(node);
          if (node.isDir && node.open && node.children) {
            walk(node.children);
          }
        }
      };
      walk(this.fileTreeData);
      return nodes;
    },

    get viewerFileName() {
      if (!this.viewerFile) return '';
      return this.viewerFile.split(/[/\\]/).pop();
    },

    sessionName(session) {
      if (session.name) return session.name;
      if (session.mode === 'managed' && session.cwd) {
        const parts = session.cwd.split(/[/\\]/);
        return parts[parts.length - 1] || parts[parts.length - 2] || session.cwd;
      }
      const parts = session.project_path.split(/[/\\]/);
      const proj = parts[parts.length - 1] || parts[parts.length - 2] || session.project_path;
      return `${session.computer_name} / ${proj}`;
    },

    startRenameSession(sessionId) {
      const session = this.sessions.find(s => s.id === sessionId);
      this.editingSessionName = sessionId;
      this.editingNameValue = session?.name || '';
      this._renameStartedAt = Date.now();
    },

    async saveSessionName(sessionId) {
      if (this.editingSessionName !== sessionId) return;
      if (this._renameStartedAt && Date.now() - this._renameStartedAt < 300) return;
      const name = this.editingNameValue.trim();
      try {
        const resp = await fetch(`/api/sessions/${sessionId}/name`, {
          method: 'PUT',
          headers: { 'Authorization': `Bearer ${this.apiKey}`, 'Content-Type': 'application/json' },
          body: JSON.stringify({ name })
        });
        if (resp.ok) {
          const updated = await resp.json();
          const idx = this.sessions.findIndex(s => s.id === sessionId);
          if (idx >= 0) this.sessions[idx] = updated;
        }
      } catch (e) {
        console.error('rename failed:', e);
      }
      this.editingSessionName = null;
    },

    cancelRenameSession() {
      this.editingSessionName = null;
    },

    async updateSkillEnforcementMode(mode) {
      if (!this.selectedSessionId) return;
      try {
        const resp = await fetch(`/api/sessions/${this.selectedSessionId}/skill-enforcement-mode`, {
          method: 'PUT',
          headers: { 'Authorization': `Bearer ${this.apiKey}`, 'Content-Type': 'application/json' },
          body: JSON.stringify({ mode })
        });
        if (resp.ok) {
          const updated = await resp.json();
          const idx = this.sessions.findIndex(s => s.id === this.selectedSessionId);
          if (idx >= 0) this.sessions[idx] = updated;
        }
      } catch (e) {
        console.error('update skill enforcement mode failed:', e);
      }
    },

    isRecentlyActive(session) {
      const state = session.activity_state || 'idle';
      if (state === 'working') return true;
      const lastSeen = new Date(session.last_seen_at);
      const thirtyMinAgo = new Date(Date.now() - 30 * 60 * 1000);
      return lastSeen > thirtyMinAgo;
    },

    sessionStatus(session) {
      if (session.mode === 'managed') {
        const state = session.activity_state || 'idle';
        if (state === 'working') return 'active';
        if (state === 'waiting') return 'waiting';
        if (state === 'input_needed') return 'input_needed';
        return 'idle';
      }
      const lastSeen = new Date(session.last_seen_at);
      const fiveMinAgo = new Date(Date.now() - 5 * 60 * 1000);
      if (lastSeen < fiveMinAgo) return 'idle';
      return session.status;
    },

    async selectSession(id) {
      this.requestNotificationPermission();
      this.mobileMenuOpen = false;
      this.mobileOverlay = null;
      // Selecting a session returns the chat pane from a pipeline run takeover
      this.closePipelineRunView();
      if (this.selectedSessionId === id) return;
      this.selectedSessionId = id;
      this.stopSessionSSE();
      // Stop voice chat when switching sessions
      if (this.voiceChatActive) {
        this.stopVoiceChat();
      }
      this.clearActivityPills();
      this.clearAgentInvocations();
      this.closeFileViewer();
      this.slashCommands = [];
      this.slashCommandsLoaded = false;
      this.showSlashMenu = false;
      this.sessionCost = null;
      this.sessionModel = null;
      // toolWorkflowRuns are global (not per-session) — do NOT clear them
      // here, otherwise pipeline runs disappear when switching sessions (#310).
      this.continuationCount = 0;
      this.isCompacting = false;
      this.sessionFiles = [];
      this.fileTreeData = [];
      this.fileContentCache = {};
      this.renderedContentCache = {};

      const sess = this.sessions.find(s => s.id === this.selectedSessionId);
      // Seed the status-line model from the stored session record so the chip
      // renders immediately, instead of waiting for the first SSE system/init
      // or model_selected event (#382). Live SSE events remain authoritative
      // and override this seed.
      if (sess && sess.model) {
        this.sessionModel = sess.model;
      }
      if (sess && sess.mode === 'managed') {
        await this.fetchManagedMessages(this.selectedSessionId);
        if (sess.activity_state === 'working') {
          this.startSessionSSE(this.selectedSessionId);
        }
        // Fetch cost summary immediately when switching to a managed session
        await this.fetchCostSummary();
      } else {
        await this.fetchTranscript(this.selectedSessionId, true);
      }
      this.loadSessionFiles(this.selectedSessionId);
      if (sess && sess.mode === 'managed') {
        this.githubIssues = [];
        this._githubIssuesAll = [];
        this.githubIssuesState = 'open';
        this.githubIssuesSearch = '';
        this.githubIssuesLimit = 10;
        this.selectedIssue = null;
        this.githubIssuesError = null;
        this.fetchGithubIssues(this.selectedSessionId);
        this.githubPulls = [];
        this._githubPullsAll = [];
        this.githubPullsState = 'open';
        this.githubPullsSearch = '';
        this.githubPullsLimit = 10;
        this.selectedPull = null;
        this.githubPullsError = null;
        this.fetchGithubPulls(this.selectedSessionId);
      }
      this.skills = [];
      this.skillsError = null;
      this.fetchSkills(this.selectedSessionId);
      this.makeTargets = [];
      this.makeTargetsError = null;
      this.fetchMakeTargets(this.selectedSessionId);
      this.activeWorkflowRun = null;
      this.workflowRunSteps = [];
      if (this.workflowRunSSE) { this.workflowRunSSE.close(); this.workflowRunSSE = null; }
      this.loadActiveWorkflowRun();
      this.focusPromptInput();
    },

    async deleteSession(id) {
      try {
        const resp = await fetch(`/api/sessions/${id}`, {
          method: 'DELETE',
          headers: { 'Authorization': `Bearer ${this.apiKey}` }
        });
        if (resp.status === 401) { this.disconnect(); return; }
        if (resp.ok) {
          if (this.selectedSessionId === id) {
            this.chatMessages = [];
            const remaining = this.sessions.filter(s => s.id !== id);
            if (remaining.length > 0) {
              this.selectSession(remaining[0].id);
            } else {
              this.selectedSessionId = null;
            }
          }
        }
      } catch (e) {}
    },

    focusPromptInput() {
      this.$nextTick(() => this.$refs.promptInput?.focus());
    },

    // Actions
    async respondToPrompt(promptId, response) {
      // Use the prompt's own session_id, not selectedSessionId, to avoid mismatches
      const prompt = this.prompts.find(p => p.id === promptId);
      const sessionId = prompt ? prompt.session_id : this.selectedSessionId;

      // If the hook has likely timed out (>2min), queue as instruction instead
      if (this.isPromptStale && sessionId) {
        try {
          const resp = await fetch(`/api/sessions/${sessionId}/instruct`, {
            method: 'POST',
            headers: {
              'Authorization': `Bearer ${this.apiKey}`,
              'Content-Type': 'application/json'
            },
            body: JSON.stringify({ message: response })
          });
          if (resp.status === 401) { this.disconnect(); return false; }
          if (resp.ok) {
            this.responseText = '';
          }
          return resp.ok;
        } catch (e) { return false; }
      }

      try {
        const resp = await fetch(`/api/prompts/${promptId}/respond`, {
          method: 'POST',
          headers: {
            'Authorization': `Bearer ${this.apiKey}`,
            'Content-Type': 'application/json'
          },
          body: JSON.stringify({ response })
        });
        if (resp.status === 401) { this.disconnect(); return; }
        if (resp.ok) {
          this.responseText = '';
          if (this.selectedSessionId) {
            this.fetchTranscript(this.selectedSessionId);
          }
        }
        return resp.ok;
      } catch (e) { return false; }
    },

    // --- Slash commands ---

    get filteredSlashCommands() {
      if (!this.showSlashMenu) return [];
      const filter = this.slashFilter.toLowerCase();
      return this.slashCommands.filter(cmd => cmd.name.toLowerCase().startsWith('/' + filter));
    },

    async loadSlashCommands() {
      if (this.slashCommandsLoaded || !this.selectedSessionId) return;
      try {
        const resp = await fetch(`/api/sessions/${this.selectedSessionId}/commands`, {
          headers: { 'Authorization': `Bearer ${this.apiKey}` }
        });
        if (resp.ok) this.slashCommands = await resp.json();
      } catch (e) {}
      this.slashCommandsLoaded = true;
    },

    onSlashInput() {
      const text = this.inputText;
      if (text.startsWith('/') && !this.shellMode && this.currentSession?.mode === 'managed') {
        this.slashFilter = text.slice(1).split(' ')[0];
        if (!text.includes(' ')) {
          this.showSlashMenu = true;
          this.slashSelectedIndex = 0;
          this.loadSlashCommands();
        } else {
          this.showSlashMenu = false;
        }
      } else {
        this.showSlashMenu = false;
      }
    },

    handleSlashKeydown(e) {
      if (this.showSlashMenu && this.filteredSlashCommands.length > 0) {
        if (e.key === 'ArrowDown') { e.preventDefault(); this.slashSelectedIndex = Math.min(this.slashSelectedIndex + 1, this.filteredSlashCommands.length - 1); return; }
        if (e.key === 'ArrowUp') { e.preventDefault(); this.slashSelectedIndex = Math.max(this.slashSelectedIndex - 1, 0); return; }
        if (e.key === 'Enter' && !e.shiftKey && !e.metaKey && !e.ctrlKey) { e.preventDefault(); this.selectSlashCommand(this.filteredSlashCommands[this.slashSelectedIndex]); return; }
        if (e.key === 'Escape') { e.preventDefault(); this.showSlashMenu = false; return; }
        if (e.key === 'Tab') { e.preventDefault(); this.selectSlashCommand(this.filteredSlashCommands[this.slashSelectedIndex]); return; }
      }
      if ((e.metaKey || e.ctrlKey) && e.key === 'Enter') { e.preventDefault(); this.handleInput(); }
    },

    selectSlashCommand(cmd) {
      if (!cmd) return;
      this.showSlashMenu = false;
      this.inputText = cmd.hasArg ? cmd.name + ' ' : cmd.name;
    },

    async executeSlashCommand(input) {
      const spaceIdx = input.indexOf(' ');
      const cmdName = (spaceIdx > 0 ? input.substring(0, spaceIdx) : input).toLowerCase();
      const cmdArg = spaceIdx > 0 ? input.substring(spaceIdx + 1).trim() : '';

      this.chatMessages.push({ role: 'user', content: input, msg_type: 'text', timestamp: new Date().toISOString() });
      this.$nextTick(() => this.scrollToBottom(true));
      this.inputText = '';
      this.$nextTick(() => { if (this.$refs.promptInput) this.$refs.promptInput.style.height = 'auto'; });

      switch (cmdName) {
        case '/resume':
          await this.openResumePicker();
          break;
        case '/clear': {
          try {
            const resp = await fetch(`/api/sessions/${this.selectedSessionId}/clear`, {
              method: 'POST',
              headers: { 'Authorization': 'Bearer ' + this.apiKey },
            });
            if (!resp.ok) {
              const errText = await resp.text();
              this.chatMessages.push({ role: 'system', content: `Clear failed: ${errText}`, msg_type: 'text', timestamp: new Date().toISOString() });
            } else {
              this.chatMessages = [];
              this.clearAgentInvocations();
              const sess = this.sessions.find(s => s.id === this.selectedSessionId);
              if (sess) sess.turn_count = 0;
            }
          } catch (e) {
            this.chatMessages.push({ role: 'system', content: `Clear failed: ${e.message}`, msg_type: 'text', timestamp: new Date().toISOString() });
          }
          break;
        }
        case '/compact': {
          const compactInstr = cmdArg || 'Please compact the conversation context and summarize what we\'ve been working on.';
          this.inputText = compactInstr;
          await this.sendManagedMessage();
          break;
        }
        case '/config': {
          const sess = this.currentSession;
          const lines = [
            `**Session ID:** ${sess?.id || 'unknown'}`,
            `**Mode:** ${sess?.mode || 'unknown'}`,
            `**CWD:** ${sess?.cwd || 'not set'}`,
            `**Allowed Tools:** ${sess?.allowed_tools || 'default'}`,
            `**Max Turns:** ${sess?.max_turns || 'unlimited'}`,
            `**Max Budget:** ${sess?.max_budget_usd ? '$' + sess.max_budget_usd.toFixed(2) : 'unlimited'}`,
            `**Auto-continue:** ${sess?.max_continuations > 0 ? sess.max_continuations + ' continuations' : 'off'}`,
            `**Activity:** ${sess?.activity_state || 'unknown'}`,
          ];
          this.chatMessages.push({ role: 'system', command: '/config', content: lines.join('\n'), msg_type: 'text', timestamp: new Date().toISOString() });
          this.$nextTick(() => this.scrollToBottom(true));
          break;
        }
        case '/context':
          this.inputText = 'List all context files currently loaded (CLAUDE.md files, .claude/settings.json, etc). Show their paths and a brief summary of what each contains.';
          await this.sendManagedMessage();
          break;
        case '/cost': {
          const sess = this.currentSession;
          const cost = this.sessionCost != null ? `$${this.sessionCost.toFixed(4)}` : 'no usage yet';
          const budget = sess?.max_budget_usd ? `$${sess.max_budget_usd.toFixed(2)}` : 'unlimited';
          this.chatMessages.push({ role: 'system', command: '/cost', content: `Session cost: ${cost} | Budget: ${budget}`, msg_type: 'text', timestamp: new Date().toISOString() });
          this.$nextTick(() => this.scrollToBottom(true));
          break;
        }
        case '/diff':
          this.inputText = 'Run `git diff` and `git diff --staged` in the working directory and show me the uncommitted changes. Be concise.';
          await this.sendManagedMessage();
          break;
        case '/doctor':
          this.inputText = 'Check the health of the current environment: verify git is available, check the working directory exists, confirm Claude Code version, and report any issues.';
          await this.sendManagedMessage();
          break;
        case '/effort': {
          const validLevels = ['low', 'medium', 'high', 'max'];
          if (!cmdArg || !validLevels.includes(cmdArg.toLowerCase())) {
            this.chatMessages.push({ role: 'system', command: '/effort', content: `Usage: /effort <${validLevels.join('|')}>\nSets reasoning effort level for subsequent messages.`, msg_type: 'text', timestamp: new Date().toISOString() });
          } else {
            this.inputText = `Set your reasoning effort to "${cmdArg.toLowerCase()}" for the rest of this session. Acknowledge briefly.`;
            await this.sendManagedMessage();
          }
          this.$nextTick(() => this.scrollToBottom(true));
          break;
        }
        case '/export': {
          const exportLines = this.chatMessages
            .filter(m => m.role !== 'system')
            .map(m => `## ${m.role === 'user' ? 'User' : 'Assistant'}\n\n${m.content}`);
          const markdown = exportLines.join('\n\n---\n\n');
          const blob = new Blob([markdown], { type: 'text/markdown' });
          const url = URL.createObjectURL(blob);
          const a = document.createElement('a');
          a.href = url;
          a.download = `conversation-${this.selectedSessionId?.substring(0, 8) || 'export'}-${new Date().toISOString().split('T')[0]}.md`;
          a.click();
          URL.revokeObjectURL(url);
          this.chatMessages.push({ role: 'system', command: '/export', content: 'Conversation exported as markdown.', msg_type: 'text', timestamp: new Date().toISOString() });
          this.$nextTick(() => this.scrollToBottom(true));
          break;
        }
        case '/help': {
          await this.loadSlashCommands();
          const helpLines = this.slashCommands.map(c => {
            const hint = c.argHint ? ' ' + c.argHint : '';
            const src = c.source !== 'builtin' ? ` [${c.source}]` : '';
            return `**${c.name}**${hint}${src} — ${c.description || ''}`;
          });
          this.chatMessages.push({ role: 'system', command: '/help', content: 'Available commands:\n\n' + helpLines.join('\n'), msg_type: 'text', timestamp: new Date().toISOString() });
          this.$nextTick(() => this.scrollToBottom(true));
          break;
        }
        case '/init':
          this.inputText = 'Initialize a CLAUDE.md file for this project. Analyze the codebase structure, build system, test commands, and key patterns, then create a comprehensive CLAUDE.md.';
          await this.sendManagedMessage();
          break;
        case '/model': {
          if (!cmdArg) {
            this.chatMessages.push({ role: 'system', command: '/model', content: 'Usage: /model <model>\nExamples: /model sonnet, /model opus, /model haiku', msg_type: 'text', timestamp: new Date().toISOString() });
          } else {
            this.chatMessages.push({ role: 'system', command: '/model', content: `Model switching requires restarting the session with --model ${cmdArg}. This is not yet supported mid-session.`, msg_type: 'text', timestamp: new Date().toISOString() });
          }
          this.$nextTick(() => this.scrollToBottom(true));
          break;
        }
        case '/add-dir': {
          if (!cmdArg) {
            this.chatMessages.push({ role: 'system', command: '/add-dir', content: 'Usage: /add-dir <path>\nAdds a directory to the session\'s allowed tool access paths.', msg_type: 'text', timestamp: new Date().toISOString() });
          } else {
            this.chatMessages.push({ role: 'system', command: '/add-dir', content: `Adding directories mid-session requires --add-dir at startup. This is not yet supported mid-session.`, msg_type: 'text', timestamp: new Date().toISOString() });
          }
          this.$nextTick(() => this.scrollToBottom(true));
          break;
        }
        case '/pr-comments':
          this.inputText = 'Check for pull request comments on the current branch. Use `gh pr view` and `gh pr comments` to show any review feedback.';
          await this.sendManagedMessage();
          break;
        case '/review':
          this.inputText = 'Review the recent code changes. Run `git diff HEAD~1` (or uncommitted changes if any) and provide a code review with suggestions for improvement.';
          await this.sendManagedMessage();
          break;
        case '/status': {
          const statusSess = this.currentSession;
          const lines = [
            `**Session:** ${statusSess?.name || statusSess?.id?.substring(0, 8) || 'unknown'}`,
            `**Activity:** ${statusSess?.activity_state || 'unknown'}`,
            `**Turns:** ${statusSess?.turn_count || 0}`,
            `**Cost:** ${this.sessionCost != null ? '$' + this.sessionCost.toFixed(4) : 'no usage yet'}`,
            `**CWD:** ${statusSess?.cwd || 'not set'}`,
          ];
          this.chatMessages.push({ role: 'system', command: '/status', content: lines.join('\n'), msg_type: 'text', timestamp: new Date().toISOString() });
          this.$nextTick(() => this.scrollToBottom(true));
          break;
        }
        default:
          await this.executeCustomCommand(input.substring(0, spaceIdx > 0 ? spaceIdx : input.length), cmdArg);
          break;
      }
    },

    async executeCustomCommand(cmdName, cmdArg) {
      try {
        const resp = await fetch(`/api/sessions/${this.selectedSessionId}/commands/content?name=${encodeURIComponent(cmdName)}`, {
          headers: { 'Authorization': `Bearer ${this.apiKey}` }
        });
        if (!resp.ok) {
          // Command not found locally — pass through to the Claude process
          // which handles skills and other slash commands natively.
          this.inputText = cmdArg ? `${cmdName} ${cmdArg}` : cmdName;
          await this.sendManagedMessage({skipPush: true});
          return;
        }
        const data = await resp.json();
        let prompt = data.content;
        if (cmdArg) {
          prompt = prompt.includes('$ARGUMENTS') ? prompt.replace(/\$ARGUMENTS/g, cmdArg) : prompt + '\n\n' + cmdArg;
        }
        this.inputText = prompt;
        await this.sendManagedMessage({skipPush: true});
      } catch (e) {
        this.chatMessages.push({ role: 'system', content: `Failed to execute ${cmdName}: ${e.message}`, msg_type: 'text', timestamp: new Date().toISOString() });
      }
    },

    // --- End slash commands ---

    // Column count for the shortcut picker grid: near-square, leaning taller
    // than wide (#404). Fed to CSS as --shortcut-cols. The formula lives only
    // in shortcut-picker-grid.js (a module, so it runs before this deferred
    // script); if it failed to load, null drops the property and CSS falls
    // back to 6 columns.
    shortcutGridCols() {
      const dims = window._ccShortcutGridDims;
      return dims ? Math.max(1, dims(this.shortcuts.length).cols) : null;
    },

    insertShortcut(value) {
      const ta = this.$refs.promptInput;
      const focused = ta && document.activeElement === ta;
      const caret = focused
        ? ta.selectionStart
        : (window._ccRememberedCaret ? window._ccRememberedCaret(this.promptCaret, this.inputText) : null);
      const res = window._ccInsertAtCaret
        ? window._ccInsertAtCaret(this.inputText, caret, value)
        : { text: (this.inputText ? this.inputText.replace(/\s*$/, ' ') : '') + value, caret: null };
      this.inputText = res.text;
      this.promptCaret = res.caret == null ? null : { pos: res.caret, text: res.text };
      // Run the same input-dependent updates as typing (auto-resize, slash menu)
      // without focusing the textarea, so the mobile keyboard stays down.
      this.$nextTick(() => {
        if (!ta) return;
        ta.dispatchEvent(new Event('input', { bubbles: true }));
        if (focused && res.caret != null) ta.setSelectionRange(res.caret, res.caret);
      });
    },

    sendShortcut(value, mode) {
      if (mode === 'insert') {
        // Insert-mode tiles fill the prompt and keep the picker open for chaining.
        this.insertShortcut(value);
        return;
      }
      this.showShortcutPicker = false;
      const sess = this.currentSession;
      if (mode === 'shell' && sess?.mode === 'managed') {
        // Managed sessions have a dedicated shell-execute path; no '!' prefix needed.
        this.inputText = value;
        this.executeShell();
      } else if (mode === 'shell') {
        // Hook sessions: Claude Code TUI interprets leading '!' as shell command.
        this.inputText = '! ' + value;
        this.handleInput();
      } else {
        this.inputText = value;
        this.handleInput();
      }
    },

    shortcutReorder(fromIdx, toIdx) {
      if (fromIdx === toIdx || fromIdx === null || toIdx === null) return;
      const [item] = this.settingsForm.shortcuts.splice(fromIdx, 1);
      this.settingsForm.shortcuts.splice(toIdx, 0, item);
    },

    shortcutDragStart(event, idx) {
      if (!this.shortcutDragFromHandle) {
        event.preventDefault();
        return;
      }
      this.shortcutDragIdx = idx;
      event.dataTransfer.effectAllowed = 'move';
      event.currentTarget.classList.add('dragging');
    },

    shortcutDragOver(event, idx) {
      if (this.shortcutDragIdx === null) return;
      event.preventDefault();
      // Clear previous indicators
      document.querySelectorAll('.shortcut-row').forEach(el => {
        el.classList.remove('drag-over-above', 'drag-over-below');
      });
      const row = event.target.closest('.shortcut-row');
      if (!row) return;
      const rect = row.getBoundingClientRect();
      const midY = rect.top + rect.height / 2;
      if (event.clientY < midY) {
        row.classList.add('drag-over-above');
        this.shortcutDragOverIdx = idx;
      } else {
        row.classList.add('drag-over-below');
        this.shortcutDragOverIdx = idx + 1;
      }
    },

    shortcutDrop(event) {
      event.preventDefault();
      this.shortcutReorder(this.shortcutDragIdx, this.shortcutDragOverIdx > this.shortcutDragIdx ? this.shortcutDragOverIdx - 1 : this.shortcutDragOverIdx);
      this.shortcutDragEnd();
    },

    shortcutDragEnd() {
      this.shortcutDragIdx = null;
      this.shortcutDragOverIdx = null;
      this.shortcutDragFromHandle = false;
      document.querySelectorAll('.shortcut-row').forEach(el => {
        el.classList.remove('dragging', 'drag-over-above', 'drag-over-below');
      });
    },

    shortcutTouchStart(event, idx) {
      event.preventDefault();
      this.shortcutDragIdx = idx;
      event.target.closest('.shortcut-row').classList.add('dragging');
    },

    shortcutTouchMove(event, idx) {
      if (this.shortcutDragIdx === null) return;
      event.preventDefault();
      const touch = event.touches[0];
      // Clear previous indicators
      document.querySelectorAll('.shortcut-row').forEach(el => {
        el.classList.remove('drag-over-above', 'drag-over-below');
      });
      const el = document.elementFromPoint(touch.clientX, touch.clientY);
      if (!el) return;
      const row = el.closest('.shortcut-row');
      if (!row) return;
      const rowIdx = parseInt(row.dataset.idx, 10);
      if (isNaN(rowIdx)) return;
      const rect = row.getBoundingClientRect();
      const midY = rect.top + rect.height / 2;
      if (touch.clientY < midY) {
        row.classList.add('drag-over-above');
        this.shortcutDragOverIdx = rowIdx;
      } else {
        row.classList.add('drag-over-below');
        this.shortcutDragOverIdx = rowIdx + 1;
      }
    },

    shortcutTouchEnd() {
      if (this.shortcutDragIdx !== null && this.shortcutDragOverIdx !== null) {
        this.shortcutReorder(this.shortcutDragIdx, this.shortcutDragOverIdx > this.shortcutDragIdx ? this.shortcutDragOverIdx - 1 : this.shortcutDragOverIdx);
      }
      this.shortcutDragEnd();
    },

    async handleInput() {
      if (!this.selectedSessionId || !this.inputText.trim()) return;
      this.showSlashMenu = false;
      // Resolve shortcuts: if full message matches a shortcut key, replace with value
      const trimmed = this.inputText.trim();
      const match = this.shortcuts.find(s => s.key === trimmed);
      if (match) {
        this.inputText = match.value;
      }
      const sess = this.currentSession;

      const action = window._ccResolveInputAction
        ? window._ccResolveInputAction(this.shellMode, sess?.mode, this.inputText)
        : (sess?.mode === 'managed' ? (this.shellMode ? 'shell' : this.inputText.trim().startsWith('/') ? 'slash' : 'managed') : 'instruct');
      if (action === 'shell') {
        await this.executeShell();
      } else if (action === 'slash') {
        await this.executeSlashCommand(this.inputText.trim());
      } else if (action === 'managed') {
        await this.sendManagedMessage();
      } else {
        await this.sendInstruction();
      }
    },

    async sendInstruction() {
      if (!this.selectedSessionId || !this.inputText.trim()) return;
      this.inputSending = true;
      try {
        const resp = await fetch(`/api/sessions/${this.selectedSessionId}/instruct`, {
          method: 'POST',
          headers: {
            'Authorization': `Bearer ${this.apiKey}`,
            'Content-Type': 'application/json'
          },
          body: JSON.stringify({ message: this.inputText.trim() })
        });
        if (resp.status === 401) { this.disconnect(); return; }
        if (resp.ok) {
          this.inputText = '';
          this.$nextTick(() => { if (this.$refs.promptInput) this.$refs.promptInput.style.height = 'auto'; });
          this.inputSuccess = true;
          setTimeout(() => this.inputSuccess = false, 1500);
        }
      } catch (e) {}
      this.inputSending = false;
      this.focusPromptInput();
    },

    async openNewSessionModal() {
      this.showNewSessionModal = true;
      this.newSessionCWD = '';
      this.newSessionAgent = 'claude';
      this.browsePath = '';
      this.browseEntries = [];
      this.browseFilter = '';
      this.browseConfirmed = false;
      this.newProjectName = '';
      this.newProjectError = '';
      this.newProjectCreating = false;
      this.showNewFolderInput = false;
      this.dirSearch = '';
      this.dirSearchResults = [];
      this.dirSearchLoading = false;
      this.dirSearchActive = false;
      // Fetch recent directories
      try {
        const res = await fetch('/api/sessions/recent-dirs', {
          headers: { 'Authorization': 'Bearer ' + this.apiKey }
        });
        if (res.ok) {
          const data = await res.json();
          this.recentDirs = data.directories || [];
        }
      } catch (e) {
        this.recentDirs = [];
      }
      await this.browseTo('');
    },

    async triggerDirSearch() {
      const q = this.dirSearch.trim();
      if (!q) {
        this.dirSearchResults = [];
        this.dirSearchLoading = false;
        this.dirSearchActive = false;
        return;
      }
      this.dirSearchActive = true;
      this.dirSearchLoading = true;
      try {
        const path = encodeURIComponent(this.browsePath || '');
        const res = await fetch(
          '/api/browse/search?path=' + path + '&q=' + encodeURIComponent(q),
          { headers: { 'Authorization': 'Bearer ' + this.apiKey } }
        );
        if (!res.ok) throw new Error(await res.text());
        const data = await res.json();
        this.dirSearchResults = data.entries || [];
      } catch (e) {
        this.dirSearchResults = [];
      } finally {
        this.dirSearchLoading = false;
      }
    },

    async browseTo(path) {
      this.browseLoading = true;
      this.browseFilter = '';
      this.browseConfirmed = false;
      try {
        const url = '/api/browse' + (path ? '?path=' + encodeURIComponent(path) : '');
        const res = await fetch(url, {
          headers: { 'Authorization': 'Bearer ' + this.apiKey }
        });
        if (!res.ok) throw new Error(await res.text());
        const data = await res.json();
        this.browsePath = data.current;
        this.browseEntries = data.entries || [];
        this.newSessionCWD = data.current;
      } catch (e) {
        this.toast('Error browsing: ' + e.message);
      }
      this.browseLoading = false;
    },

    abbreviatePath(fullPath) {
      const parts = fullPath.split('/');
      // Assume home dir is first 3 parts: /Users/username or /home/username
      const home = parts.slice(0, 3).join('/');
      if (fullPath.startsWith(home + '/')) {
        const rest = fullPath.slice(home.length);
        // Get parent dir, not the dir itself
        const lastSlash = rest.lastIndexOf('/');
        return lastSlash > 0 ? '~' + rest.slice(0, lastSlash) : '~';
      }
      const lastSlash = fullPath.lastIndexOf('/');
      return lastSlash > 0 ? fullPath.slice(0, lastSlash) : fullPath;
    },

    get breadcrumbs() {
      if (!this.browsePath) return [];
      const home = this.browsePath.split('/').slice(0, 3).join('/'); // e.g. /Users/username
      const parts = this.browsePath.split('/').filter(Boolean);
      const crumbs = [];
      let accumulated = '';
      for (let i = 0; i < parts.length; i++) {
        accumulated += '/' + parts[i];
        const isHome = accumulated === home;
        crumbs.push({
          label: isHome ? '~' : parts[i],
          path: accumulated,
          skipPrior: isHome
        });
      }
      const homeIdx = crumbs.findIndex(c => c.skipPrior);
      return homeIdx >= 0 ? crumbs.slice(homeIdx) : crumbs;
    },

    get filteredBrowseEntries() {
      if (!this.browseFilter) return this.browseEntries;
      const q = this.browseFilter.toLowerCase();
      return this.browseEntries.filter(e => e.name.toLowerCase().includes(q));
    },

    get isValidNewProjectName() {
      const name = this.newProjectName.trim();
      if (!name) return false;
      return /^[a-zA-Z0-9]([a-zA-Z0-9._-]{0,253}[a-zA-Z0-9])?$/.test(name);
    },

    handleBrowseInputKeydown(event) {
      if (event.key !== 'Enter') return;
      event.preventDefault();
      const val = this.newSessionCWD.trim();
      if (!val) return;

      // If the input differs from the browsed path, browse to it first
      if (val !== this.browsePath) {
        this.browseConfirmed = false;
        this.browseTo(val);
        return;
      }

      // Same path as browsed — if already confirmed, create the session
      if (this.browseConfirmed) {
        this.createManagedSession();
      } else {
        this.browseConfirmed = true;
      }
    },

    async createManagedSession() {
      if (!this.newSessionCWD.trim()) return;
      const payload = { cwd: this.newSessionCWD.trim() };
      if (this.newSessionAgent !== 'claude') payload.agent = this.newSessionAgent;
      await this.postSessionCreate(payload);
    },

    async selectRecentDir(path) {
      this.newSessionCWD = path;
      const payload = { cwd: path };
      if (this.newSessionAgent !== 'claude') payload.agent = this.newSessionAgent;
      await this.postSessionCreate(payload);
    },

    // Shared create path. On 409 opens the conflict dialog instead of erroring.
    async postSessionCreate(payload) {
      try {
        const res = await fetch('/api/sessions/create', {
          method: 'POST',
          headers: { 'Authorization': 'Bearer ' + this.apiKey, 'Content-Type': 'application/json' },
          body: JSON.stringify(payload)
        });
        if (res.status === 409 && !payload.worktree) {
          this.openSessionConflict(payload.cwd);
          return;
        }
        if (!res.ok) throw new Error(await res.text());
        const sess = await res.json();
        this.showNewSessionModal = false;
        this.newSessionCWD = '';
        this.sessionConflict = { open: false, cwd: '', name: '' };
        await this.pollState();
        this.selectSession(sess.id);
        this.toast('Session created');
      } catch (e) {
        this.toast('Error: ' + e.message);
      }
    },

    openSessionConflict(cwd) {
      this.sessionConflict = { open: true, cwd, name: '' };
    },

    async resolveConflict(decision) {
      const result = window._ccResolveSessionConflict(decision, {
        cwd: this.sessionConflict.cwd,
        name: this.sessionConflict.name,
        sessions: this.sessions,
      });
      if (result.action === 'error') {
        this.toast(result.message);
        return;
      }
      if (result.action === 'select') {
        this.sessionConflict = { open: false, cwd: '', name: '' };
        this.showNewSessionModal = false;
        this.selectSession(result.sessionId);
        return;
      }
      await this.postSessionCreate(result.payload);
    },

    async createNewProject() {
      if (!this.isValidNewProjectName || this.newProjectCreating) return;
      this.newProjectCreating = true;
      this.newProjectError = '';
      try {
        const res = await fetch('/api/sessions/create-project', {
          method: 'POST',
          headers: { 'Authorization': 'Bearer ' + this.apiKey, 'Content-Type': 'application/json' },
          body: JSON.stringify({ parent_path: this.browsePath, name: this.newProjectName.trim() })
        });
        if (!res.ok) {
          const errText = await res.text();
          if (res.status === 409) {
            this.newProjectError = errText.includes('directory already exists')
              ? 'Directory already exists. Select it from the list above.'
              : 'A session already exists for this directory.';
          } else if (res.status === 400) {
            this.newProjectError = 'Invalid name. Use letters, numbers, hyphens, dots, or underscores.';
          } else {
            this.newProjectError = 'Failed to create project. Please try again.';
          }
          return;
        }
        const sess = await res.json();
        this.showNewSessionModal = false;
        this.newProjectName = '';
        this.newProjectError = '';
        this.toast('Project created');
        await this.pollState();
        this.selectSession(sess.id);
      } catch (e) {
        this.newProjectError = 'Error: ' + e.message;
      } finally {
        this.newProjectCreating = false;
      }
    },

    async uploadImage(event) {
      const files = Array.from(event.target.files || []);
      if (!files.length || !this.selectedSessionId) return;

      if (this.pendingImages.length + files.length > 7) {
        this.toast('Maximum 7 images per message');
        event.target.value = '';
        return;
      }

      this.imageUploading = true;
      for (const file of files) {
        if (!file.type.startsWith('image/')) {
          this.toast(`${file.name}: not an image, skipped`);
          continue;
        }
        if (file.size > 20 * 1024 * 1024) {
          this.toast(`${file.name}: must be under 20MB, skipped`);
          continue;
        }
        try {
          const formData = new FormData();
          formData.append('image', file);
          const res = await fetch(`/api/sessions/${this.selectedSessionId}/upload`, {
            method: 'POST',
            headers: { 'Authorization': 'Bearer ' + this.apiKey },
            body: formData
          });
          if (!res.ok) throw new Error(await res.text());
          const data = await res.json();
          const preview = await new Promise((resolve, reject) => {
            const reader = new FileReader();
            reader.onload = (e) => resolve(e.target.result);
            reader.onerror = () => reject(new Error('Failed to read file'));
            reader.readAsDataURL(file);
          });
          this.pendingImages.push({ id: data.image_id, preview, filename: data.filename });
        } catch (e) {
          this.toast('Upload failed: ' + e.message);
        }
      }
      this.imageUploading = false;
      event.target.value = '';
    },

    clearPendingImages() {
      this.pendingImages = [];
    },

    removePendingImage(index) {
      this.pendingImages.splice(index, 1);
    },

    async sendManagedMessage(opts) {
      if ((!this.inputText.trim() && !this.pendingImages.length) || !this.selectedSessionId) return;
      const msg = this.inputText.trim();
      this.inputText = '';
      this.$nextTick(() => { if (this.$refs.promptInput) this.$refs.promptInput.style.height = 'auto'; });
      this.interimTranscript = '';
      this.inputSending = true;

      const images = [...this.pendingImages];
      this.clearPendingImages();

      try {
        const body = { message: msg, model: this.selectedModel };
        if (images.length) body.image_ids = images.map(img => img.id);

        const res = await fetch(`/api/sessions/${this.selectedSessionId}/message`, {
          method: 'POST',
          headers: { 'Authorization': 'Bearer ' + this.apiKey, 'Content-Type': 'application/json' },
          body: JSON.stringify(body)
        });
        if (!res.ok) throw new Error(await res.text());

        // Add user message to chat immediately (skip if caller already pushed one)
        if (!opts?.skipPush) {
          const label = images.length === 1 ? `[Screenshot: ${images[0].filename}]` : `[${images.length} images]`;
          const userMsg = { role: 'user', content: msg || label, msg_type: 'text', timestamp: new Date().toISOString() };
          if (images.length) {
            userMsg.images = images.map(img => ({ preview: img.preview, filename: img.filename }));
          }
          this.chatMessages.push(userMsg);
          this.$nextTick(() => this.scrollToBottom(true));
        }

        // Start activity pills
        this.clearActivityPills();
        this.addActivityPill('Thinking...', 'active');
        this.resetStalenessTimer();

        // Ensure SSE is connected (reuse existing connection if open)
        await this.ensureSSEConnected(this.selectedSessionId);
      } catch (e) {
        this.toast('Error: ' + e.message);
      }
      this.inputSending = false;
      this.focusPromptInput();
    },

    async executeShell(opts) {
      const cmd = (opts && opts.command) ? opts.command.trim() : this.inputText.trim();
      if (!cmd || !this.selectedSessionId) return;
      const background = (opts && opts.background) || this.shellBackground;
      if (!(opts && opts.command)) {
        this.inputText = '';
        this.$nextTick(() => { if (this.$refs.promptInput) this.$refs.promptInput.style.height = 'auto'; });
      }
      this.inputSending = true;

      // Generate ID client-side so placeholders and SSE are ready before
      // the backend starts broadcasting events (fixes stale UI on fast commands).
      const commandId = 'shell-' + Date.now() + '-' + Math.random().toString(36).slice(2, 8);
      this.activeShellId = commandId;

      // Create placeholder messages immediately so SSE events have targets
      this.chatMessages.push({
        role: 'shell',
        content: cmd,
        shellId: commandId,
        cwd: this.currentSession?.cwd || '',
        timestamp: new Date().toISOString()
      });

      this.chatMessages.push({
        role: 'shell_output',
        stdout: '',
        stderr: '',
        exitCode: null,
        timedOut: false,
        shellId: commandId,
        complete: false,
        timestamp: new Date().toISOString()
      });

      this.$nextTick(() => this.scrollToBottom(true));

      try {
        // Ensure SSE is connected BEFORE sending the command
        await this.ensureSSEConnected(this.selectedSessionId);

        const payload = { command: cmd, id: commandId };
        if (background) {
          payload.background = true;
        } else {
          payload.timeout = 30;
        }

        const res = await fetch(`/api/sessions/${this.selectedSessionId}/shell`, {
          method: 'POST',
          headers: { 'Authorization': 'Bearer ' + this.apiKey, 'Content-Type': 'application/json' },
          body: JSON.stringify(payload)
        });
        if (!res.ok) throw new Error(await res.text());
      } catch (e) {
        // Remove placeholder messages on error
        this.chatMessages = this.chatMessages.filter(m => m.shellId !== commandId);
        this.activeShellId = null;
        this.toast('Error: ' + e.message);
      }
      this.inputSending = false;
      this.focusPromptInput();
    },

    toggleVoiceChat() {
      if (this.voiceChatActive) {
        this.stopVoiceChat();
      } else {
        this.startVoiceChat();
      }
    },

    startVoiceChat() {
      const SpeechRecognition = window.SpeechRecognition || window.webkitSpeechRecognition;
      if (!SpeechRecognition) {
        this.toast('Speech recognition not supported in this browser');
        return;
      }

      this.speechRecognition = new SpeechRecognition();
      this.speechRecognition.continuous = true;
      this.speechRecognition.interimResults = true;
      this.speechRecognition.lang = 'en-US';

      this.speechRecognition.onstart = () => {
        this.isListening = true;
      };

      this.speechRecognition.onend = () => {
        this.isListening = false;
        // Restart if voice chat is still active and not paused for TTS
        if (this.voiceChatActive && !this.ttsSpeaking) {
          try {
            this.speechRecognition.start();
          } catch (e) {
            // Ignore — may already be started
          }
        }
      };

      this.speechRecognition.onresult = (event) => {
        let interim = '';
        let final = '';
        for (let i = event.resultIndex; i < event.results.length; i++) {
          const transcript = event.results[i][0].transcript;
          if (event.results[i].isFinal) {
            final += transcript;
          } else {
            interim += transcript;
          }
        }

        // Show interim text in textarea as preview
        if (interim) {
          this.interimTranscript = interim;
          this.inputText = interim;
        }

        // Auto-send final transcript
        if (final.trim()) {
          this.interimTranscript = '';
          this.inputText = final.trim();
          this.sendManagedMessage();
        }
      };

      this.speechRecognition.onerror = (event) => {
        if (event.error === 'no-speech') {
          // Normal — just means silence, will restart via onend
          return;
        }
        if (event.error === 'not-allowed' || event.error === 'service-not-allowed') {
          this.toast('Microphone access denied. Please allow microphone permissions.');
          this.stopVoiceChat();
          return;
        }
        if (event.error === 'audio-capture') {
          this.toast('No microphone found. Please check your audio settings.');
          this.stopVoiceChat();
          return;
        }
        // For other errors, try to keep going
        console.warn('Speech recognition error:', event.error);
      };

      this.voiceChatActive = true;
      try {
        this.speechRecognition.start();
      } catch (e) {
        this.toast('Failed to start speech recognition: ' + e.message);
        this.voiceChatActive = false;
      }
    },

    stopVoiceChat() {
      this.voiceChatActive = false;
      this.isListening = false;
      const savedInterim = this.interimTranscript;
      this.interimTranscript = '';
      if (this.inputText === savedInterim) {
        this.inputText = '';
      }
      if (this.speechRecognition) {
        this.speechRecognition.onend = null; // Prevent restart loop
        this.speechRecognition.abort();
        this.speechRecognition = null;
      }
      // Stop any ongoing TTS
      window.speechSynthesis.cancel();
      this.ttsSpeaking = false;
    },

    speakText(text) {
      if (!this.voiceChatActive || !text.trim()) return;
      const utterance = new SpeechSynthesisUtterance(text);
      utterance.onstart = () => {
        this.ttsSpeaking = true;
        // Pause recognition to prevent echo
        if (this.speechRecognition && this.isListening) {
          try {
            this.speechRecognition.stop();
          } catch (e) {
            // Ignore
          }
        }
      };
      utterance.onend = () => {
        this.ttsSpeaking = false;
        // Resume recognition after TTS finishes
        if (this.voiceChatActive && this.speechRecognition && !this.isListening) {
          try {
            this.speechRecognition.start();
          } catch (e) {
            // Ignore — may already be started
          }
        }
      };
      utterance.onerror = () => {
        this.ttsSpeaking = false;
        // Resume recognition even on TTS error
        if (this.voiceChatActive && this.speechRecognition && !this.isListening) {
          try {
            this.speechRecognition.start();
          } catch (e) {
            // Ignore
          }
        }
      };
      window.speechSynthesis.speak(utterance);
    },

    ensureSSEConnected(sessionId) {
      // If already connected to this session, resolve immediately
      if (this.sessionSSE && this.sessionSSE.readyState === EventSource.OPEN) {
        return Promise.resolve();
      }
      this.startSessionSSE(sessionId);
      return new Promise((resolve) => {
        if (!this.sessionSSE) { resolve(); return; }
        if (this.sessionSSE.readyState === EventSource.OPEN) { resolve(); return; }
        const onOpen = () => {
          clearTimeout(timer);
          resolve();
        };
        this.sessionSSE.addEventListener('open', onOpen, { once: true });
        // Timeout fallback — don't block forever if connection fails
        const timer = setTimeout(resolve, 3000);
      });
    },

    startSessionSSE(sessionId) {
      this.stopSessionSSE();
      const url = `/api/sessions/${sessionId}/stream?token=${encodeURIComponent(this.apiKey)}`;
      this.sessionSSE = new EventSource(url);
      this.resetHeartbeatTimer();

      // Check for pending permission on reconnect
      fetch(`/api/sessions/${sessionId}/pending-permission`, {
        headers: { 'Authorization': `Bearer ${this.apiKey}` }
      }).then(r => r.json()).then(data => {
        if (data.pending) {
          this.pendingPermission = data;
        }
      }).catch(() => {});

      // Pending question state is now sent by the server as an SSE event
      // on connect — no fetch needed.

      this.sessionSSE.onmessage = (event) => {
        try {
          const data = JSON.parse(event.data);

          // Any successful message means connection is alive — reset reconnect counter
          this.sseReconnectAttempts = 0;

          // Heartbeat: just reset the timer and return
          if (data.type === 'heartbeat') {
            this.resetHeartbeatTimer();
            return;
          }

          // Pending question pushed via SSE (replaces polling)
          if (data.type === 'pending_question' && data.pending && data.questions && data.questions.length > 0) {
            this.showQuestionCard(data.tool_use_id, data.questions, data.created_at);
            return;
          }

          // Question cleared (answered or dismissed elsewhere)
          if (data.type === 'question_cleared') {
            this.pendingQuestion = null;
            window._ccQuestionAnswers.markQuestionCardsCleared(this.chatMessages);
            return;
          }

          // Permission request dismissed by the controller (a web message
          // dismissed its dialog): drop the stale Allow/Deny card.
          if (data.type === 'permission_cleared') {
            this.pendingPermission = null;
            return;
          }

          // Reset both timers on any real event
          this.resetStalenessTimer();
          this.resetHeartbeatTimer();

          // Claude Workflow tool run snapshot (autoship pipelines etc.) —
          // upsert into the live run card state and sync to sidebar.
          if (data.type === 'workflow_run') {
            data._sessionId = sessionId;
            const sess = this.sessions.find(s => s.id === sessionId);
            data._sessionName = sess ? this.sessionName(sess) : sessionId;
            this.toolWorkflowRuns = window._ccUpsertWorkflowRun(this.toolWorkflowRuns, data);
            this.syncToolWorkflowToSidebar(data);
            return;
          }

          // Shell events
          if (data.type === 'shell_start') {
            this.activeShellId = data.id;
            return;
          }
          if (data.type === 'shell_output') {
            const outputMsg = this.chatMessages.find(m => m.role === 'shell_output' && m.shellId === data.id);
            if (outputMsg) {
              if (data.stream === 'stderr') {
                outputMsg.stderr += data.text;
              } else {
                outputMsg.stdout += data.text;
              }
              this.$nextTick(() => this.scrollToBottom(false));
            }
            return;
          }
          if (data.type === 'shell_exit') {
            const outputMsg = this.chatMessages.find(m => m.role === 'shell_output' && m.shellId === data.id);
            if (outputMsg) {
              outputMsg.exitCode = data.code;
              outputMsg.timedOut = data.timeout || false;
              outputMsg.complete = true;
            }
            this.activeShellId = null;
            // Keep SSE open — the stream is shared with chat events and a
            // turn may still be in flight. Heartbeats keep it alive when idle.
            return;
          }

          if (data.type === 'turn_count') {
            const sess = this.sessions.find(s => s.id === sessionId);
            if (sess) sess.turn_count = data.turn_count;
            return;
          }

          if (data.type === 'auto_continuing') {
            this.continuationCount = data.continuation_count || 0;
            this.chatMessages.push({
              id: 'auto-continue-' + Date.now(),
              role: 'system',
              content: `Auto-continuing (${data.continuation_count}/${data.max_continuations})...`,
              isAutoContinue: true
            });
            // Reset turn threshold tracker since turn count will reset
            this.lastTurnThreshold = 0;
            this.$nextTick(() => this.scrollToBottom(true));
            return;
          }

          if (data.type === 'compacting') {
            this.isCompacting = true;
            this.chatMessages.push({
              id: 'compact-' + Date.now(),
              role: 'system',
              content: 'Running /compact to reduce context size...',
              isAutoContinue: true
            });
            this.$nextTick(() => this.scrollToBottom(true));
            return;
          }

          if (data.type === 'compact_complete') {
            this.isCompacting = false;
            this.clearAgentInvocations();
            this.chatMessages.push({
              id: 'compact-done-' + Date.now(),
              role: 'system',
              content: 'Compact complete.',
              isAutoContinue: true
            });
            this.$nextTick(() => this.scrollToBottom(true));
            return;
          }

          if (data.type === 'auto_continue_exhausted') {
            this.chatMessages.push({
              id: 'auto-exhausted-' + Date.now(),
              role: 'system',
              content: data.reason === 'no_progress'
                ? 'Auto-continue stopped: not making progress. Send a message to continue.'
                : `Auto-continue limit reached (${data.continuation_count}). Send a message to continue.`,
              isAutoContinue: true
            });
            this.$nextTick(() => this.scrollToBottom(true));
            // Don't return — let the done handler below close the SSE
          }

          if (data.type === 'input_request') {
            this.pendingPermission = data;
            return;
          }

          if (data.type === 'notification') {
            this.chatMessages.push({
              id: 'notification-' + Date.now(),
              role: 'system',
              content: data.message || 'Claude sent a notification'
            });
            this.$nextTick(() => this.scrollToBottom(true));
            return;
          }

          if (data.type === 'mod_state') {
            import('./mod-bar.js').then(({ routeModEvent }) => {
              const result = routeModEvent(this.modState, data);
              if (result.handled) {
                this.modState = result.state;
              }
            });
            return;
          }

          if (data.type === 'budget_exceeded') {
            this.chatMessages.push({
              id: 'budget-' + Date.now(),
              role: 'system',
              content: `Cost estimate ($${(data.total || 0).toFixed(2)}) has exceeded this session's budget ($${(data.budget || 0).toFixed(2)}). Informational only — the session keeps running.`
            });
            this.$nextTick(() => this.scrollToBottom(true));
            return;
          }

          if (data.type === 'done' || data.type === 'result') {
            // Track cost from result events — always, including compact turns
            if (data.type === 'result' && data.cost != null) {
              this.sessionCost = (this.sessionCost || 0) + data.cost;
            }
            // Skip pill state updates during compact to avoid UI artifacts
            if (data.type === 'result' && this.isCompacting) {
              return;
            }
            // Mark the current active pill as completed (don't clear — pills persist until next message)
            const activePill = this.chatMessages.find(m => m.role === 'activity' && m.pillState === 'active');
            if (activePill) {
              const elapsed = Math.round((Date.now() - (this.currentPillStart || Date.now())) / 1000);
              activePill.pillState = 'completed';
              activePill.duration = elapsed + 's';
            }
            this.clearStalenessTimer();
          }
          if (data.type === 'done') {
            this.pendingPermission = null;
            this.pendingQuestion = null;
            this.chatMessages = this.chatMessages.filter(m => m.role !== 'question_stuck' && m.role !== 'question_error');
            this.finalizeAgentInvocations();
            // Keep the SSE connection open: in interactive mode the Claude
            // process outlives the turn and can produce more output (e.g.
            // resuming after a background task completes). Server heartbeats
            // keep the idle connection alive.
            return;
          }

          // Narration: Claude's thinking summaries and per-tool intent lines,
          // rendered as dimmed secondary chat entries (narration-render.js)
          if (data.type === 'narration') {
            const narr = (typeof window._ccNarrationFromSSE === 'function')
              ? window._ccNarrationFromSSE(data) : null;
            if (narr) {
              this.chatMessages.push(narr);
              this.$nextTick(() => this.scrollToBottom());
            }
            return;
          }

          // Activity pill: tool_use blocks in assistant messages
          if (data.type === 'assistant' && data.message && Array.isArray(data.message.content)) {
            for (const block of data.message.content) {
              if (block.type === 'tool_use') {
                const label = this.extractToolContext(block);
                this.addActivityPill(label, 'active');
                this.trackAgentInvocation(block, label);

                if (block.name === 'AskUserQuestion') {
                  const questions = block.input && Array.isArray(block.input.questions) && block.input.questions.length > 0
                    ? block.input.questions
                    : null;
                  if (questions) {
                    this.showQuestionCard(block.id, questions, new Date().toISOString());
                  } else {
                    this.chatMessages.push({
                      id: 'question-error-' + Date.now(),
                      role: 'question_error',
                      timestamp: new Date().toISOString()
                    });
                    this.$nextTick(() => this.scrollToBottom(true));
                    this.scheduleQuestionRetry(block.id);
                  }
                }
              }
            }
          }

          // Activity pill: tool_result means Claude is thinking again
          if (data.type === 'tool_result') {
            this.addActivityPill('Thinking...', 'active');
            this.completeLastAgentInvocation(data);
          }

          // Update displayed model when server applies routing
          if (data.type === 'model_selected' && data.model) {
            this.sessionModel = data.model;
          }

          // Capture model name from system init event
          if (data.type === 'system' && data.subtype === 'init' && data.model) {
            this.sessionModel = data.model;
          }

          // Only display assistant messages and error events
          if (data.type === 'assistant' && data.message) {
            // Extract text blocks from message content
            let textParts = [];
            const contentArr = data.message.content || [];
            if (Array.isArray(contentArr)) {
              for (const block of contentArr) {
                if (block.type === 'text' && block.text) {
                  textParts.push(block.text);
                }
              }
            } else if (typeof data.message.content === 'string') {
              textParts.push(data.message.content);
            } else if (typeof data.message === 'string') {
              textParts.push(data.message);
            }
            if (textParts.length > 0) {
              this.chatMessages.push({
                role: 'assistant',
                content: textParts.join('\n'),
                msg_type: 'text',
                timestamp: new Date().toISOString()
              });
              // Speak assistant text if voice chat is active
              if (this.voiceChatActive) {
                this.speakText(textParts.join('\n'));
              }
              this.$nextTick(() => this.scrollToBottom());
            }
          } else if (data.type === 'system' && data.error) {
            // Show error messages from the server
            this.chatMessages.push({
              role: 'system',
              content: data.stderr || data.message || 'Process error (exit code ' + data.exit_code + ')',
              msg_type: 'text',
              timestamp: new Date().toISOString()
            });
            this.$nextTick(() => this.scrollToBottom());
          } else if (data.type === 'harness_interrupt') {
            // Controller-originated interrupt (issue #410): shown as its own
            // notice so it is never mistaken for a user rejection.
            const hiMsg = (window._ccHarnessInterruptFromEvent || (() => null))(data);
            if (hiMsg) {
              this.chatMessages.push(hiMsg);
              this.$nextTick(() => this.scrollToBottom());
            }
          } else if (data.type === 'system' && data.reaped === true) {
            // Idle reaper closed the process (issue #390). The next message
            // respawns it with --resume, so tell the user and mark it idle.
            const reapMsg = (window._ccApplyReapEvent || (() => null))(this.sessions, this.selectedSessionId, data);
            if (reapMsg) {
              this.chatMessages.push(reapMsg);
              this.$nextTick(() => this.scrollToBottom());
            }
          }
          // Worktree CWD change — refresh the entire file tree and git info
          if (data.type === 'cwd_change' && data.cwd) {
            this.loadSessionFiles(this.selectedSessionId);
            return;
          }
          // Extract file paths from tool_use events for the file tree
          if (data.type === 'assistant' && data.message && data.message.content && Array.isArray(data.message.content)) {
            for (const block of data.message.content) {
              if (block.type === 'tool_use' && block.input && block.input.file_path) {
                if (['Edit', 'Write', 'Read'].includes(block.name)) {
                  const action = block.name.toLowerCase();
                  const existing = this.sessionFiles.find(f => f.path === block.input.file_path);
                  if (existing) {
                    // Update action on existing entry (file already in tree from filetree endpoint)
                    if (!existing.action || (action === 'edit' || action === 'write')) {
                      existing.action = action;
                      this.fileTreeData = this.buildFileTree(this.sessionFiles);
                    }
                  } else {
                    this.sessionFiles.push({ path: block.input.file_path, action, git_status: 'M' });
                    this.fileTreeData = this.buildFileTree(this.sessionFiles);
                  }
                }
              }
            }
          }
          // Skip: system init, user echo, result, tool_use, tool_result
        } catch (e) {
          // Ignore unparseable lines
        }
      };

      this.sessionSSE.onerror = () => {
        this.attemptSSEReconnect(sessionId);
      };
    },

    attemptSSEReconnect(sessionId) {
      // Close the broken connection
      if (this.sessionSSE) {
        this.sessionSSE.close();
        this.sessionSSE = null;
      }
      this.clearHeartbeatTimer();

      // Don't reconnect if we've switched sessions
      if (sessionId !== this.selectedSessionId) return;

      // Cap reconnect attempts — higher limit to survive long compacts
      if (this.sseReconnectAttempts >= 20) {
        this.addActivityPill('Connection lost — reconnect failed', 'disconnected');
        this.sseReconnectAttempts = 0;
        // Mark tool workflow runs from this session as terminal
        this.toolWorkflowRuns = window._ccMarkSessionRunsTerminal(this.toolWorkflowRuns, sessionId);
        this.loadPipelineRuns();
        return;
      }

      // Exponential backoff: 1s, 2s, 4s, 8s... capped at 30s
      const delay = Math.min(1000 * Math.pow(2, this.sseReconnectAttempts), 30000);
      this.sseReconnectAttempts++;

      this.sseReconnectTimer = setTimeout(async () => {
        if (sessionId !== this.selectedSessionId) return;
        try {
          const resp = await fetch(`/api/sessions/${sessionId}`, {
            headers: { 'Authorization': `Bearer ${this.apiKey}` }
          });
          // On 429, wait longer before retrying — don't cascade
          if (resp.status === 429) {
            this.attemptSSEReconnect(sessionId);
            return;
          }
          if (!resp.ok) throw new Error(`session fetch ${resp.status}`);
        } catch (e) {
          this.attemptSSEReconnect(sessionId);
          return;
        }
        // Reload messages to catch anything broadcast while disconnected —
        // events are not replayed on reconnect, only persisted to the DB.
        await this.fetchManagedMessages(sessionId);
        this.startSessionSSE(sessionId);
      }, delay);
    },

    stopSessionSSE() {
      // Clear any pending reconnect
      if (this.sseReconnectTimer) {
        clearTimeout(this.sseReconnectTimer);
        this.sseReconnectTimer = null;
      }
      this.sseReconnectAttempts = 0;
      if (this.sessionSSE) {
        this.sessionSSE.close();
        this.sessionSSE = null;
      }
      this.clearHeartbeatTimer();
    },

    async respondToPermission(decision) {
      if (!this.pendingPermission || !this.selectedSessionId) return;
      try {
        await fetch(`/api/sessions/${this.selectedSessionId}/permission-respond`, {
          method: 'POST',
          headers: {
            'Authorization': `Bearer ${this.apiKey}`,
            'Content-Type': 'application/json'
          },
          body: JSON.stringify({ decision })
        });
      } catch (e) {
        console.error('Failed to respond to permission:', e);
      }
      this.pendingPermission = null;
    },

    // showQuestionCard is the single entry point for surfacing an
    // AskUserQuestion. Both front-end paths (the typed pending_question SSE
    // event and the raw assistant tool_use block) call it, and it dedups by
    // tool_use_id so the buffered-transcript flush at resolution time can't
    // push a second, unanswerable copy of a question already shown.
    showQuestionCard(toolUseId, questions, timestamp) {
      const exists = window._ccQuestionCardExists || (() => false);
      if (exists(this.chatMessages, toolUseId)) return false;
      this.pendingQuestion = { toolUseId, questions, timestamp };
      this.pendingQuestionOtherTexts = {};
      this.chatMessages.push(window._ccQuestionAnswers.newQuestionCard(toolUseId, questions, timestamp));
      this.$nextTick(() => this.scrollToBottom(true));
      return true;
    },

    selectQuestionOption(msg, questionIdx, optionIdx, label) {
      if (msg.answered || !msg.selectedOptions) return;
      msg.selectedOptions[questionIdx] = optionIdx;
      msg.answerTexts[questionIdx] = label;
      if (msg.questions.length === 1) {
        this.submitAllQuestionAnswers(msg);
      }
    },

    selectQuestionOther(msg, questionIdx, text) {
      if (msg.answered || !text || !msg.selectedOptions) return;
      msg.selectedOptions[questionIdx] = -1;
      msg.answerTexts[questionIdx] = text;
      if (msg.questions.length === 1) {
        this.submitAllQuestionAnswers(msg);
      }
    },

    clearQuestionSelection(msg, questionIdx) {
      if (msg.answered) return;
      delete msg.selectedOptions[questionIdx];
      delete msg.answerTexts[questionIdx];
    },

    toggleQuestionOption(msg, questionIdx, optionIdx) {
      if (msg.answered) return;
      window._ccQuestionAnswers.toggleMultiSelection(msg, questionIdx, optionIdx);
    },

    isQuestionOptionSelected(msg, questionIdx, optionIdx) {
      return window._ccQuestionAnswers.isQuestionOptionSelected(msg, questionIdx, optionIdx);
    },

    questionNeedsSubmitButton(msg) {
      return window._ccQuestionAnswers.needsSubmitButton(msg);
    },

    questionAnswerLabel(msg, questionIdx) {
      return window._ccQuestionAnswers.answerLabel(msg, questionIdx);
    },

    allQuestionsSelected(msg) {
      if (!msg.questions || !msg.selectedOptions) return false;
      for (let i = 0; i < msg.questions.length; i++) {
        if (!window._ccQuestionAnswers.questionHasAnswer(msg, i)) return false;
      }
      return true;
    },

    async submitAllQuestionAnswers(msg) {
      if (msg.answered || !this.selectedSessionId) return;
      if (!this.allQuestionsSelected(msg)) return;
      this.pendingQuestion = null;
      const sessionId = this.selectedSessionId;
      const err = await window._ccQuestionAnswers.submitQuestionResponse(msg, (payload) =>
        fetch(`/api/sessions/${sessionId}/question-respond`, {
          method: 'POST',
          headers: {
            'Authorization': `Bearer ${this.apiKey}`,
            'Content-Type': 'application/json'
          },
          body: JSON.stringify(payload)
        })
      );
      if (err) {
        console.error('Failed to respond to question:', err);
        this.toast('Failed to send answer: ' + err.message);
      }
    },

    scheduleQuestionRetry(toolUseId) {
      let attempts = 0;
      const maxAttempts = 3;
      const retryInterval = 2000;
      const doRetry = () => {
        if (attempts >= maxAttempts || !this.selectedSessionId) {
          const errMsg = this.chatMessages.find(m => m.role === 'question_error');
          if (errMsg) errMsg.retryExhausted = true;
          return;
        }
        attempts++;
        fetch(`/api/sessions/${this.selectedSessionId}/pending-question`, {
          headers: { 'Authorization': `Bearer ${this.apiKey}` }
        }).then(r => r.json()).then(data => {
          if (data.pending && data.questions && data.questions.length > 0) {
            const errIdx = this.chatMessages.findIndex(m => m.role === 'question_error');
            if (errIdx >= 0) this.chatMessages.splice(errIdx, 1);
            this.showQuestionCard(data.tool_use_id, data.questions, data.created_at);
          } else {
            setTimeout(doRetry, retryInterval);
          }
        }).catch(() => setTimeout(doRetry, retryInterval));
      };
      setTimeout(doRetry, retryInterval);
    },

    async retryQuestion() {
      if (!this.selectedSessionId) return;
      const errIdx = this.chatMessages.findIndex(m => m.role === 'question_error');
      if (errIdx >= 0) this.chatMessages.splice(errIdx, 1);
      try {
        const r = await fetch(`/api/sessions/${this.selectedSessionId}/pending-question`, {
          headers: { 'Authorization': `Bearer ${this.apiKey}` }
        });
        const data = await r.json();
        if (data.pending && data.questions && data.questions.length > 0) {
          this.showQuestionCard(data.tool_use_id, data.questions, data.created_at);
        } else {
          this.toast('No pending question found');
        }
      } catch (e) {
        this.toast('Failed to fetch question: ' + e.message);
      }
    },

    async dismissQuestion() {
      if (!this.selectedSessionId) return;
      try {
        await fetch(`/api/sessions/${this.selectedSessionId}/question-dismiss`, {
          method: 'POST',
          headers: {
            'Authorization': `Bearer ${this.apiKey}`,
            'Content-Type': 'application/json'
          }
        });
      } catch (e) {
        console.error('Failed to dismiss question:', e);
      }
      this.pendingQuestion = null;
      const errIdx = this.chatMessages.findIndex(m => m.role === 'question_error');
      if (errIdx >= 0) this.chatMessages.splice(errIdx, 1);
      const qIdx = this.chatMessages.findIndex(m => m.role === 'question' && !m.answered);
      if (qIdx >= 0) {
        this.chatMessages[qIdx].answered = true;
        this.chatMessages[qIdx].answerText = 'Dismissed';
      }
    },

    async interruptSession() {
      if (!this.selectedSessionId) return;
      try {
        await fetch(`/api/sessions/${this.selectedSessionId}/interrupt`, {
          method: 'POST',
          headers: { 'Authorization': 'Bearer ' + this.apiKey }
        });
        this.toast('Session interrupted');
      } catch (e) {
        this.toast('Error: ' + e.message);
      }
    },

    async openResumePicker() {
      this.resumeLoading = true;
      this.showResumePicker = true;
      this.resumableSessions = [];
      try {
        const res = await fetch(`/api/sessions/${this.selectedSessionId}/resumable`, {
          headers: { 'Authorization': 'Bearer ' + this.apiKey }
        });
        if (res.status === 404) {
          this.toast('No previous CLI sessions found for this project');
          this.showResumePicker = false;
          this.resumeLoading = false;
          return;
        }
        if (!res.ok) throw new Error(await res.text());
        const data = await res.json();
        this.resumableSessions = data.sessions || [];
      } catch (e) {
        this.toast('Error: ' + e.message);
        this.showResumePicker = false;
      }
      this.resumeLoading = false;
    },

    async resumeSession(claudeSessionId, summary) {
      try {
        const res = await fetch(`/api/sessions/${this.selectedSessionId}/resume`, {
          method: 'POST',
          headers: { 'Authorization': 'Bearer ' + this.apiKey, 'Content-Type': 'application/json' },
          body: JSON.stringify({ session_id: claudeSessionId })
        });
        if (!res.ok) throw new Error(await res.text());
        const data = await res.json();
        this.showResumePicker = false;

        // Show recent messages from the resumed session for context
        this.chatMessages = (data.recent_messages || []).map(m => ({
          role: m.role,
          content: m.content,
          msg_type: 'text',
          timestamp: new Date().toISOString()
        }));
        this.$nextTick(() => this.scrollToBottom(true));
        this.toast('Resumed: ' + (summary || 'session'));
      } catch (e) {
        this.toast('Error: ' + e.message);
      }
    },

    async fetchManagedMessages(sessionId) {
      if (!sessionId) return;
      this.chatLoading = true;
      try {
        const res = await fetch(`/api/sessions/${sessionId}/messages`, {
          headers: { 'Authorization': 'Bearer ' + this.apiKey }
        });
        if (!res.ok) return;
        const msgs = await res.json();
        this.chatMessages = (msgs || [])
          .filter(m => m.role === 'user' || m.role === 'assistant' || m.role === 'narration' || m.msg_type === 'narration' || m.role === 'activity' || m.role === 'shell' || m.role === 'shell_output' || m.role === 'harness_interrupt' || (m.role === 'system' && m.content && (m.content.includes('"error"') || m.content.startsWith('Auto-continu'))))
          .map(m => {
            const narr = (typeof window._ccNarrationFromHistory === 'function')
              ? window._ccNarrationFromHistory(m) : null;
            if (narr) return narr;
            if (m.role === 'harness_interrupt') {
              const hi = (window._ccHarnessInterruptFromHistory || (() => null))(m);
              if (hi) return hi;
            }
            if (m.role === 'activity') {
              return {
                role: 'activity',
                content: m.content,
                originalLabel: m.content,
                pillState: 'completed',
                duration: null,
                timestamp: m.created_at
              };
            }
            if (m.role === 'shell') {
              return { role: 'shell', content: m.content, shellId: null, cwd: '', timestamp: m.created_at };
            }
            if (m.role === 'shell_output') {
              try {
                const parsed = JSON.parse(m.content);
                return {
                  role: 'shell_output',
                  stdout: parsed.stdout || '',
                  stderr: parsed.stderr || '',
                  exitCode: parsed.exit_code,
                  timedOut: parsed.timed_out || false,
                  shellId: null,
                  complete: true,
                  timestamp: m.created_at
                };
              } catch (e) {
                return { role: 'shell_output', stdout: m.content, stderr: '', exitCode: null, timedOut: false, shellId: null, complete: true, timestamp: m.created_at };
              }
            }
            if (m.role === 'system' && m.content && m.content.startsWith('Auto-continu')) {
              return {
                role: 'system',
                content: m.content,
                isAutoContinue: true,
                timestamp: m.created_at
              };
            }
            return {
              role: m.role,
              content: m.content,
              msg_type: 'text',
              timestamp: m.created_at
            };
          });
        this.$nextTick(() => this.scrollToBottom(true));
      } catch (e) {
        console.error('Failed to fetch messages:', e);
      }
      this.chatLoading = false;
    },

    // Skills methods
    async fetchSkills(sessionId) {
      if (!sessionId) return;
      this.skillsLoading = true;
      this.skillsError = null;
      try {
        const resp = await fetch(`/api/sessions/${sessionId}/skills`, {
          headers: { 'Authorization': 'Bearer ' + this.apiKey }
        });
        if (resp.status === 401) { this.disconnect(); return; }
        if (!resp.ok) {
          this.skillsError = 'Failed to load skills';
          return;
        }
        const raw = await resp.json() || [];
        raw.sort((a, b) => a.name.localeCompare(b.name, undefined, { sensitivity: 'base' }));
        this.skills = raw;
      } catch (e) {
        this.skillsError = e.message || 'Failed to load skills';
      } finally {
        this.skillsLoading = false;
      }
    },

    expandSkills() {
      this.skillsExpanded = !this.skillsExpanded;
      if (this.skillsExpanded) {
        this.fetchSkills(this.selectedSessionId);
      }
    },

    get filteredSkills() {
      let list = this.skills;
      if (this.skillsFilter === 'global') list = list.filter(s => s.dir !== 'project');
      else if (this.skillsFilter === 'project') list = list.filter(s => s.dir === 'project');
      if (this.skillsTextFilter) {
        if (typeof window._ccFilterByText === 'function') {
          list = window._ccFilterByText(list, this.skillsTextFilter, s => s.name);
        } else {
          const q = this.skillsTextFilter.toLowerCase();
          list = list.filter(s => (s.name || '').toLowerCase().includes(q));
        }
      }
      return list;
    },

    sendSkill(skillName) {
      if (!this.selectedSessionId || !skillName) return;
      this.inputText = '/' + skillName;
      const sess = this.currentSession;
      if (sess && sess.mode === 'managed') {
        this.$nextTick(() => this.sendManagedMessage());
      } else {
        this.$nextTick(() => this.handleInput());
      }
    },

    insertSkill(skillName) {
      if (!skillName) return;
      const cmd = '/' + skillName;
      this.inputText = this.inputText ? this.inputText + ' ' + cmd : cmd;
      this.$nextTick(() => {
        const el = this.$refs.promptInput;
        if (el) {
          el.focus();
          el.style.height = 'auto';
          el.style.height = el.scrollHeight + 'px';
        }
      });
    },

    // Make targets methods
    async fetchMakeTargets(sessionId) {
      if (!sessionId) return;
      this.makeTargetsLoading = true;
      this.makeTargetsError = null;
      try {
        const resp = await fetch(`/api/sessions/${sessionId}/make-targets`, {
          headers: { 'Authorization': 'Bearer ' + this.apiKey }
        });
        if (resp.status === 401) { this.disconnect(); return; }
        if (!resp.ok) {
          this.makeTargetsError = 'Failed to load make targets';
          return;
        }
        const raw = await resp.json() || [];
        this.makeTargets = raw;
      } catch (e) {
        this.makeTargetsError = e.message || 'Failed to load make targets';
      } finally {
        this.makeTargetsLoading = false;
      }
    },

    expandMakeTargets() {
      this.makeTargetsExpanded = !this.makeTargetsExpanded;
      if (this.makeTargetsExpanded) {
        this.fetchMakeTargets(this.selectedSessionId);
      }
    },

    // Fetch make targets only when stale/empty — avoids redundant requests
    // on every mobile tab switch while guaranteeing the list is populated.
    ensureMakeTargets() {
      if (this.makeTargets.length === 0 && !this.makeTargetsLoading) {
        this.fetchMakeTargets(this.selectedSessionId);
      }
    },

    get filteredMakeTargets() {
      let list = this.makeTargets;
      if (this.makeTargetsTextFilter) {
        if (typeof window._ccFilterByText === 'function') {
          list = window._ccFilterByText(list, this.makeTargetsTextFilter, t => t.name);
        } else {
          const q = this.makeTargetsTextFilter.toLowerCase();
          list = list.filter(t => (t.name || '').toLowerCase().includes(q));
        }
      }
      return list;
    },

    sendMakeTarget(targetName) {
      if (!this.selectedSessionId || !targetName) return;
      this.inputText = 'make ' + targetName;
      this.$nextTick(() => this.executeShell({ background: true }));
    },

    insertMakeTarget(targetName) {
      if (!targetName) return;
      const cmd = 'make ' + targetName;
      this.inputText = this.inputText ? this.inputText + ' ' + cmd : cmd;
      this.$nextTick(() => {
        const el = this.$refs.promptInput;
        if (el) {
          el.focus();
          el.style.height = 'auto';
          el.style.height = el.scrollHeight + 'px';
        }
      });
    },

    // GitHub Issues methods
    async fetchGithubIssues(sessionId) {
      if (!sessionId) return;
      const search = this.githubIssuesSearch.trim();
      if (this._githubIssuesAll.length > 0) {
        if (search) {
          this._filterIssuesLocally(search);
        } else {
          this.githubIssues = this._githubIssuesAll.slice(0, this.githubIssuesLimit);
          this.githubIssuesHasMore = this._githubIssuesAll.length > this.githubIssuesLimit;
        }
        return;
      }
      this.githubIssuesLoading = true;
      this.githubIssuesError = null;
      try {
        const params = new URLSearchParams({
          state: this.githubIssuesState,
          limit: '100',
        });
        const resp = await fetch(`/api/sessions/${sessionId}/github/issues?${params}`, {
          headers: { 'Authorization': 'Bearer ' + this.apiKey }
        });
        if (resp.status === 401) { this.disconnect(); return; }
        if (!resp.ok) {
          const text = await resp.text();
          this.githubIssuesError = text || 'Failed to load issues';
          return;
        }
        const data = await resp.json();
        const all = data.issues || [];
        this._githubIssuesAll = all;
        if (data.repo) this.githubRepo = data.repo;
        if (search) {
          this._filterIssuesLocally(search);
        } else {
          this.githubIssues = all.slice(0, this.githubIssuesLimit);
          this.githubIssuesHasMore = all.length > this.githubIssuesLimit;
        }
        this.fetchBatchLinkedPRs(sessionId, this.githubIssues);
      } catch (e) {
        this.githubIssuesError = e.message || 'Failed to load issues';
      } finally {
        this.githubIssuesLoading = false;
      }
    },

    _filterIssuesLocally(search) {
      const q = search.toLowerCase();
      const filtered = this._githubIssuesAll.filter(issue =>
        (issue.title && issue.title.toLowerCase().includes(q)) ||
        (issue.author && issue.author.toLowerCase().includes(q)) ||
        (issue.number && String(issue.number).includes(q))
      );
      this.githubIssues = filtered.slice(0, this.githubIssuesLimit);
      this.githubIssuesHasMore = filtered.length > this.githubIssuesLimit;
    },

    async fetchIssueDetail(sessionId, number) {
      if (!sessionId) return;
      this.selectedIssueLoading = true;
      this.issueComments = [];
      this.issueCommentsLoading = true;
      // Close any open file/pull viewer and open issue in viewer panel
      this.closeFileViewer();
      this.selectedPull = null;
      if (this.isMobile()) { this.mobileOverlay = 'issue'; }
      try {
        const resp = await fetch(`/api/sessions/${sessionId}/github/issues/${number}`, {
          headers: { 'Authorization': 'Bearer ' + this.apiKey }
        });
        if (resp.status === 401) { this.disconnect(); return; }
        if (!resp.ok) return;
        this.selectedIssue = await resp.json();
        this.fetchIssueComments(sessionId, number);
        this.fetchIssueLinkedPRs(sessionId, number);
      } catch (e) {
        // Ignore — keep selectedIssue as null
      } finally {
        this.selectedIssueLoading = false;
      }
    },

    closeIssueViewer() {
      this.selectedIssue = null;
      this.selectedPull = null;
      this.issueComments = [];
      this.issueCommentsLoading = false;
    },

    toggleIssueState(state) {
      this.githubIssuesState = state;
      this.githubIssuesLimit = 10;
      this.selectedIssue = null;
      this._githubIssuesAll = [];
      this.fetchGithubIssues(this.selectedSessionId);
    },

    refreshIssues() {
      this._githubIssuesAll = [];
      this.fetchGithubIssues(this.selectedSessionId);
    },

    expandIssues() {
      this.issuesExpanded = !this.issuesExpanded;
      if (this.issuesExpanded) {
        this.fetchGithubIssues(this.selectedSessionId);
      }
    },

    searchIssues() {
      if (this._searchIssuesTimer) clearTimeout(this._searchIssuesTimer);
      this._searchIssuesTimer = setTimeout(() => {
        this.githubIssuesLimit = 10;
        this.fetchGithubIssues(this.selectedSessionId);
      }, 300);
    },

    loadMoreIssues() {
      this.githubIssuesLimit += 10;
      this.fetchGithubIssues(this.selectedSessionId);
    },

    generateIssuePrompt(issue) {
      const prompt = `Work on GitHub issue #${issue.number}: "${issue.title}"

Requirements:
${issue.body || '(No description provided)'}

Create a feature branch, implement the solution, and open a draft PR linking to issue #${issue.number}.`;
      this.inputText = prompt;
      this.$nextTick(() => {
        const textarea = document.querySelector('.instruction-bar textarea');
        if (textarea) {
          textarea.style.height = 'auto';
          textarea.style.height = Math.min(textarea.scrollHeight, 150) + 'px';
        }
      });
    },

    issueTimeAgo(dateStr) {
      if (!dateStr) return '';
      const date = new Date(dateStr);
      const seconds = Math.floor((Date.now() - date.getTime()) / 1000);
      if (seconds < 60) return 'just now';
      const minutes = Math.floor(seconds / 60);
      if (minutes < 60) return `${minutes}m ago`;
      const hours = Math.floor(minutes / 60);
      if (hours < 24) return `${hours}h ago`;
      return `${Math.floor(hours / 24)}d ago`;
    },

    renderMarkdown(text) {
      const fallback = text || '';
      if (typeof marked === 'undefined') return fallback;
      const html = marked.parse(fallback);
      if (typeof DOMPurify !== 'undefined') return DOMPurify.sanitize(html);
      return html;
    },

    issueLabelStyle(label) {
      if (!label || !label.color) return '';
      const hex = label.color.replace('#', '');
      const r = parseInt(hex.substring(0, 2), 16);
      const g = parseInt(hex.substring(2, 4), 16);
      const b = parseInt(hex.substring(4, 6), 16);
      return `background: rgba(${r},${g},${b},0.2); color: rgb(${r},${g},${b}); border-color: rgba(${r},${g},${b},0.4);`;
    },

    async fetchBatchLinkedPRs(sessionId, issues) {
      if (!sessionId || !issues || issues.length === 0) return;
      const numbers = issues.map(i => i.number).join(',');
      try {
        const resp = await fetch(`/api/sessions/${sessionId}/github/issues/linked?issues=${numbers}`, {
          headers: { 'Authorization': 'Bearer ' + this.apiKey }
        });
        if (!resp.ok) return;
        const data = await resp.json();
        const map = { ...this.issueLinkedPRs };
        for (const item of data) {
          map[item.issue_number] = item.linked_prs || [];
        }
        this.issueLinkedPRs = map;
      } catch (e) {
        // Non-critical — badges just won't show
      }
    },

    async fetchIssueComments(sessionId, number) {
      this.issueCommentsLoading = true;
      try {
        const resp = await fetch(`/api/sessions/${sessionId}/github/issues/${number}/comments`, {
          headers: { 'Authorization': 'Bearer ' + this.apiKey }
        });
        if (!resp.ok) return;
        this.issueComments = await resp.json();
      } catch (e) {
        this.issueComments = [];
      } finally {
        this.issueCommentsLoading = false;
      }
    },

    async fetchIssueLinkedPRs(sessionId, number) {
      try {
        const resp = await fetch(`/api/sessions/${sessionId}/github/issues/${number}/linked-prs`, {
          headers: { 'Authorization': 'Bearer ' + this.apiKey }
        });
        if (!resp.ok) return;
        const prs = await resp.json();
        this.issueLinkedPRs = { ...this.issueLinkedPRs, [number]: prs };
      } catch (e) {
        // Non-critical
      }
    },

    linkedPRsForIssue(number) {
      return this.issueLinkedPRs[number] || [];
    },

    prStateBadgeStyle(pr) {
      if (pr.is_draft) return 'background:rgba(110,118,129,0.3);color:#8b949e;';
      if (pr.state === 'closed') return 'background:rgba(248,81,73,0.2);color:#f85149;';
      if (pr.state === 'open') return 'background:rgba(35,134,54,0.2);color:#3fb950;';
      return 'background:rgba(139,92,246,0.2);color:#a78bfa;';
    },

    prStateLabel(pr) {
      if (pr.is_draft) return 'Draft';
      if (pr.state === 'closed') return 'Merged';
      if (pr.state === 'open') return 'Open';
      return pr.state;
    },

    // GitHub Pull Requests methods
    async fetchGithubPulls(sessionId) {
      if (!sessionId) return;
      const search = this.githubPullsSearch.trim();
      if (this._githubPullsAll.length > 0) {
        if (search) {
          this._filterPullsLocally(search);
        } else {
          this.githubPulls = this._githubPullsAll.slice(0, this.githubPullsLimit);
          this.githubPullsHasMore = this._githubPullsAll.length > this.githubPullsLimit;
        }
        return;
      }
      this.githubPullsLoading = true;
      this.githubPullsError = null;
      try {
        const params = new URLSearchParams({
          state: this.githubPullsState,
          limit: '100',
        });
        const resp = await fetch(`/api/sessions/${sessionId}/github/pulls?${params}`, {
          headers: { 'Authorization': 'Bearer ' + this.apiKey }
        });
        if (resp.status === 401) { this.disconnect(); return; }
        if (!resp.ok) {
          const text = await resp.text();
          this.githubPullsError = text || 'Failed to load pull requests';
          return;
        }
        const data = await resp.json();
        const all = data.pulls || [];
        this._githubPullsAll = all;
        if (data.repo) this.githubRepo = data.repo;
        if (search) {
          this._filterPullsLocally(search);
        } else {
          this.githubPulls = all.slice(0, this.githubPullsLimit);
          this.githubPullsHasMore = all.length > this.githubPullsLimit;
        }
      } catch (e) {
        this.githubPullsError = e.message || 'Failed to load pull requests';
      } finally {
        this.githubPullsLoading = false;
      }
    },

    _filterPullsLocally(search) {
      const q = search.toLowerCase();
      const filtered = this._githubPullsAll.filter(pull =>
        (pull.title && pull.title.toLowerCase().includes(q)) ||
        (pull.author && pull.author.toLowerCase().includes(q)) ||
        (pull.number && String(pull.number).includes(q))
      );
      this.githubPulls = filtered.slice(0, this.githubPullsLimit);
      this.githubPullsHasMore = filtered.length > this.githubPullsLimit;
    },

    switchToPullBranch(pull) {
      if (!this.selectedSessionId || !pull || !pull.head_branch) return;
      const branch = pull.head_branch;
      // The branch name comes from the PR head ref, which any PR author controls;
      // reject anything that could smuggle shell metacharacters.
      if (!/^[A-Za-z0-9._\/-]{1,200}$/.test(branch) || branch.startsWith('-') || branch.includes('..')) return;
      const sess = this.currentSession;
      // Use a direct shell command instead of a Claude prompt to avoid wasting credits (issue #337).
      // Stash any uncommitted changes, git fetch origin, then checkout the PR branch.
      const cmd = 'git stash --include-untracked 2>/dev/null; git fetch origin ' + branch + ' && git checkout ' + branch;
      if (sess && sess.mode === 'managed') {
        this.$nextTick(() => this.executeShell({ command: cmd }));
      } else {
        // Hook sessions: set as instruction with shell prefix so the TUI interprets it.
        this.inputText = '!' + cmd;
        this.$nextTick(() => this.sendInstruction());
      }
    },

    async fetchPullDetail(sessionId, number) {
      if (!sessionId) return;
      this.selectedPullLoading = true;
      this.closeFileViewer();
      this.closeIssueViewer();
      if (this.isMobile()) { this.mobileOverlay = 'issue'; }
      try {
        const resp = await fetch(`/api/sessions/${sessionId}/github/pulls/${number}`, {
          headers: { 'Authorization': 'Bearer ' + this.apiKey }
        });
        if (resp.status === 401) { this.disconnect(); return; }
        if (!resp.ok) return;
        this.selectedPull = await resp.json();
      } catch (e) {
        // Ignore
      } finally {
        this.selectedPullLoading = false;
      }
    },

    closePullViewer() {
      this.selectedPull = null;
    },

    togglePullState(state) {
      this.githubPullsState = state;
      this.githubPullsLimit = 10;
      this.selectedPull = null;
      this._githubPullsAll = [];
      this.fetchGithubPulls(this.selectedSessionId);
    },

    refreshPulls() {
      this._githubPullsAll = [];
      this.fetchGithubPulls(this.selectedSessionId);
    },

    expandPulls() {
      this.pullsExpanded = !this.pullsExpanded;
      if (this.pullsExpanded) {
        this.fetchGithubPulls(this.selectedSessionId);
      }
    },

    searchPulls() {
      if (this._searchPullsTimer) clearTimeout(this._searchPullsTimer);
      this._searchPullsTimer = setTimeout(() => {
        this.githubPullsLimit = 10;
        this.fetchGithubPulls(this.selectedSessionId);
      }, 300);
    },

    loadMorePulls() {
      this.githubPullsLimit += 10;
      this.fetchGithubPulls(this.selectedSessionId);
    },

    generatePullPrompt(pull) {
      const prompt = `Review pull request #${pull.number}: "${pull.title}"

Description:
${pull.body || '(No description provided)'}

Please review this PR and provide feedback.`;
      this.inputText = prompt;
      this.$nextTick(() => {
        const textarea = document.querySelector('.instruction-bar textarea');
        if (textarea) {
          textarea.style.height = 'auto';
          textarea.style.height = Math.min(textarea.scrollHeight, 150) + 'px';
        }
      });
    },

    // File browser methods
    async loadSessionFiles(sessionId) {
      this.renderedContentCache = {};
      if (!sessionId) { this.sessionFiles = []; this.fileTreeData = []; this.gitInfo = null; return; }
      try {
        const resp = await fetch(`/api/sessions/${sessionId}/filetree`, {
          headers: { 'Authorization': 'Bearer ' + this.apiKey }
        });
        if (!resp.ok) {
          // Fallback to old endpoint if filetree not available
          const fallback = await fetch(`/api/sessions/${sessionId}/files`, {
            headers: { 'Authorization': 'Bearer ' + this.apiKey }
          });
          if (!fallback.ok) { this.sessionFiles = []; this.fileTreeData = []; this.gitInfo = null; return; }
          const data = await fallback.json();
          this.sessionFiles = data.files || [];
          this.fileTreeData = this.buildFileTree(this.sessionFiles);
          this.gitInfo = null;
          return;
        }
        const data = await resp.json();
        this.sessionFiles = data.files || [];
        this.fileTreeData = this.buildFileTree(this.sessionFiles);
        this.gitInfo = data.git || null;
      } catch (e) {
        this.sessionFiles = [];
        this.fileTreeData = [];
        this.gitInfo = null;
      }
    },

    buildFileTree(files) {
      if (!files || files.length === 0) return [];
      // Normalize all paths to forward slashes for consistent cross-platform handling
      const normalizedFiles = files.map(f => ({ ...f, _normPath: f.path.replace(/\\/g, '/') }));
      const paths = normalizedFiles.map(f => f._normPath);
      const prefix = this.commonPrefix(paths);
      const root = {};
      for (const file of normalizedFiles) {
        const rel = file._normPath.substring(prefix.length).replace(/^\//, '');
        const parts = rel.split('/');
        let node = root;
        for (let i = 0; i < parts.length; i++) {
          if (!node[parts[i]]) node[parts[i]] = {};
          if (i < parts.length - 1) { node = node[parts[i]]; }
          else { node[parts[i]]._file = file; }
        }
      }
      const toArray = (obj, depth, parentPath) => {
        const entries = Object.entries(obj).filter(([k]) => k !== '_file');
        entries.sort(([a, aVal], [b, bVal]) => {
          const aDir = !aVal._file; const bDir = !bVal._file;
          if (aDir !== bDir) return aDir ? -1 : 1;
          return a.localeCompare(b);
        });
        const result = [];
        for (const [name, val] of entries) {
          if (val._file) {
            result.push({
              name, path: val._file.path,
              action: val._file.action || null,
              gitStatus: val._file.git_status || null,
              isDir: false, depth, open: false, children: []
            });
          } else {
            const dirPath = parentPath ? parentPath + '/' + name : prefix + name;
            const children = toArray(val, depth + 1, dirPath);
            // Directories are collapsed by default; open if small or has changes
            const hasChanges = children.some(c => c.gitStatus || c.action || (c.isDir && c.open));
            result.push({ name, path: dirPath, isDir: true, depth, open: hasChanges, children, action: null, gitStatus: null });
          }
        }
        return result;
      };
      return toArray(root, 0, '');
    },

    commonPrefix(paths) {
      if (paths.length === 0) return '';
      if (paths.length === 1) return paths[0].substring(0, paths[0].lastIndexOf('/') + 1);
      let prefix = paths[0];
      for (let i = 1; i < paths.length; i++) {
        while (prefix.length > 0 && !paths[i].startsWith(prefix)) {
          prefix = prefix.substring(0, prefix.lastIndexOf('/'));
        }
      }
      if (prefix && !prefix.endsWith('/')) prefix = prefix.substring(0, prefix.lastIndexOf('/') + 1);
      return prefix || '/';
    },

    toggleDir(node) { node.open = !node.open; },

    async openFileViewer(filePath) {
      if (this.viewerFile === filePath) { this.closeFileViewer(); return; }
      this.selectedIssue = null; // Close issue viewer if open
      this.viewerFile = filePath;
      if (this.isMobile()) { this.mobileOverlay = 'file'; }
      this.viewerMode = 'full';
      this.viewerContent = '';
      this.viewerLoading = false;
      this.viewerBinary = false;
      this.viewerTruncated = false;
      this.viewerDiffs = [];
      this.viewerDiffHtml = '';
      this.viewerFullHtml = '';
      this.viewerFileType = '';

      // Default to full view — fetch and render immediately
      await this.switchToFullView();
    },

    async switchToDiffView() {
      this.viewerMode = 'diff';
      if (!this.viewerFile || this.viewerDiffHtml) return;

      this.viewerLoading = true;
      try {
        const params = new URLSearchParams({ path: this.viewerFile, session_id: this.selectedSessionId });
        const resp = await fetch('/api/files/diff?' + params, {
          headers: { 'Authorization': 'Bearer ' + this.apiKey }
        });
        if (resp.ok) {
          const data = await resp.json();
          this.viewerDiffHtml = this.renderDiffHtml(data);
        }
      } catch (e) {
        // Ignore — will show empty diff
      }
      this.viewerLoading = false;
    },

    async switchToFullView() {
      this.viewerMode = 'full';
      if (!this.viewerFile) return;

      const cacheKey = this.viewerFile + '::' + this.selectedSessionId;

      if (this.renderedContentCache[cacheKey]) {
        const cached = this.renderedContentCache[cacheKey];
        this.viewerFullHtml = cached.html;
        this.viewerFileType = cached.fileType;
        this.viewerBinary = cached.binary;
        this.viewerTruncated = cached.truncated;
        return;
      }

      // Media files (images, video, audio) skip the JSON content fetch
      // and go straight to the renderer which uses the raw endpoint
      const mediaExt = this.viewerFile.split('.').pop().toLowerCase();
      const mediaExts = [
        'png', 'jpg', 'jpeg', 'gif', 'webp', 'ico', 'bmp',
        'mp4', 'webm', 'mov', 'avi', 'mkv', 'm4v',
        'mp3', 'wav', 'ogg', 'm4a', 'flac', 'aac', 'wma'
      ];
      if (mediaExts.includes(mediaExt)) {
        const renderer = this.getRenderer(this.viewerFile);
        this.viewerFileType = renderer.label;
        this.viewerFullHtml = renderer.render('', this.viewerFile);
        this.renderedContentCache[cacheKey] = {
          html: this.viewerFullHtml,
          fileType: this.viewerFileType,
          // Not "binary" in the viewer sense: media renders via the raw endpoint.
          // A true value here made cache hits show "Binary file — cannot display".
          binary: false,
          truncated: false,
        };
        return;
      }

      const rawCacheKey = this.viewerFile + ':' + this.selectedSessionId;
      let data;
      if (this.fileContentCache[rawCacheKey]) {
        data = this.fileContentCache[rawCacheKey];
      } else {
        this.viewerLoading = true;
        try {
          const params = new URLSearchParams({ path: this.viewerFile, session_id: this.selectedSessionId });
          const resp = await fetch('/api/files/content?' + params, {
            headers: { 'Authorization': 'Bearer ' + this.apiKey }
          });
          if (!resp.ok) { this.viewerFullHtml = '<pre>' + this.escapeHtml('Error loading file.') + '</pre>'; return; }
          data = await resp.json();
          if (!data.exists) { this.viewerFullHtml = '<pre>' + this.escapeHtml('File no longer exists on disk.') + '</pre>'; return; }
          this.fileContentCache[rawCacheKey] = data;
        } catch (e) {
          this.viewerFullHtml = '<pre>' + this.escapeHtml('Error loading file.') + '</pre>';
          return;
        } finally {
          this.viewerLoading = false;
        }
      }

      this.viewerBinary = data.binary || false;
      this.viewerTruncated = data.truncated || false;

      const ext = this.viewerFile.split('.').pop().toLowerCase();
      const imageExts = ['png', 'jpg', 'jpeg', 'gif', 'svg', 'webp', 'ico', 'bmp'];
      if (data.binary && !imageExts.includes(ext)) {
        this.viewerFullHtml = '<div class="binary-fallback">Binary file \u2014 cannot display preview.</div>';
        this.viewerFileType = 'Binary';
        return;
      }

      const renderer = this.getRenderer(this.viewerFile);
      this.viewerFileType = renderer.label;
      this.viewerFullHtml = renderer.render(data.content, this.viewerFile);

      this.renderedContentCache[cacheKey] = {
        html: this.viewerFullHtml,
        fileType: this.viewerFileType,
        binary: this.viewerBinary,
        truncated: this.viewerTruncated,
      };
    },

    renderDiffHtml(data) {
      const esc = s => s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;');
      if (data.status === 'new' && data.content) {
        return '<pre class="git-diff-content">' +
          data.content.split('\n').map(l => '<span class="diff-line diff-add">' + esc('+ ' + l) + '</span>').join('\n') +
          '</pre>';
      }
      if (data.diff) {
        return '<pre class="git-diff-content">' +
          data.diff.split('\n').map(l => {
            let cls = '';
            if (l.startsWith('+') && !l.startsWith('+++')) cls = 'diff-add';
            else if (l.startsWith('-') && !l.startsWith('---')) cls = 'diff-remove';
            else if (l.startsWith('@@')) cls = 'diff-hunk';
            else if (l.startsWith('diff ') || l.startsWith('index ') || l.startsWith('---') || l.startsWith('+++')) cls = 'diff-meta';
            return '<span class="diff-line' + (cls ? ' ' + cls : '') + '">' + esc(l) + '</span>';
          }).join('\n') +
          '</pre>';
      }
      return '';
    },

    closeFileViewer() {
      this.viewerFile = null;
      this.viewerDiffs = [];
      this.viewerDiffHtml = '';
      this.viewerContent = '';
      this.viewerFullHtml = '';
      this.viewerFileType = '';
    },

    // --- Standalone File Browser Panel ---

    async openFileBrowserPanel(path) {
      this.fbPanelOpen = true;
      this.fbFilePath = '';
      this.fbFileContent = '';
      this.fbError = '';
      this.fbFilter = '';
      await this.fbNavigate(path || '');
    },

    closeFileBrowserPanel() {
      this.fbPanelOpen = false;
      this.fbFilePath = '';
      this.fbFileContent = '';
    },

    async fbNavigate(path) {
      this.fbLoading = true;
      this.fbError = '';
      this.fbFilePath = '';
      this.fbFileContent = '';
      this.fbFilter = '';
      try {
        const params = new URLSearchParams();
        if (path) params.set('path', path);
        if (this.fbShowHidden) params.set('hidden', 'true');
        const resp = await fetch('/api/filebrowser?' + params, {
          headers: { 'Authorization': 'Bearer ' + this.apiKey }
        });
        if (!resp.ok) {
          const errData = await resp.json().catch(() => ({}));
          this.fbError = errData.error || 'Failed to load directory';
          this.fbLoading = false;
          return;
        }
        const data = await resp.json();
        this.fbPath = data.current || '';
        this.fbEntries = data.entries || [];
        this.fbParent = data.parent || '';
      } catch (e) {
        this.fbError = 'Network error loading directory';
      }
      this.fbLoading = false;
    },

    async fbOpenFile(entry) {
      if (entry.is_dir) {
        await this.fbNavigate(entry.path);
        return;
      }
      this.fbFileLoading = true;
      this.fbFilePath = entry.path;
      this.fbFileContent = '';
      this.fbFileBinary = false;
      this.fbFileTruncated = false;
      this.fbFileSize = entry.size || 0;
      this.fbFileModified = entry.modified || '';
      try {
        const params = new URLSearchParams({ path: entry.path });
        const resp = await fetch('/api/filebrowser/content?' + params, {
          headers: { 'Authorization': 'Bearer ' + this.apiKey }
        });
        if (!resp.ok) {
          this.fbFileContent = 'Error loading file.';
          this.fbFileLoading = false;
          return;
        }
        const data = await resp.json();
        this.fbFileBinary = data.binary || false;
        this.fbFileTruncated = data.truncated || false;
        this.fbFileSize = data.size || 0;
        this.fbFileModified = data.modified || '';
        if (data.binary) {
          this.fbFileContent = '';
        } else {
          this.fbFileContent = data.content || '';
        }
      } catch (e) {
        this.fbFileContent = 'Error loading file.';
      }
      this.fbFileLoading = false;
    },

    fbCloseFile() {
      this.fbFilePath = '';
      this.fbFileContent = '';
      this.fbFileBinary = false;
      this.fbFileTruncated = false;
    },

    async fbToggleHidden() {
      this.fbShowHidden = !this.fbShowHidden;
      await this.fbNavigate(this.fbPath);
    },

    async fbGoUp() {
      if (this.fbParent) {
        await this.fbNavigate(this.fbParent);
      }
    },

    get fbFilteredEntries() {
      if (!this.fbFilter) return this.fbEntries;
      const q = this.fbFilter.toLowerCase();
      return this.fbEntries.filter(e => e.name.toLowerCase().includes(q));
    },

    get fbBreadcrumbs() {
      if (!this.fbPath) return [];
      const parts = this.fbPath.replace(/\\/g, '/').split('/').filter(Boolean);
      const crumbs = [{ label: '/', path: '/' }];
      let current = '';
      for (const part of parts) {
        current += '/' + part;
        crumbs.push({ label: part, path: current });
      }
      return crumbs;
    },

    fbFormatSize(bytes) {
      if (bytes == null || bytes < 0) return '—';
      if (bytes === 0) return '0 B';
      const units = ['B', 'KB', 'MB', 'GB', 'TB'];
      let i = 0;
      let size = bytes;
      while (size >= 1024 && i < units.length - 1) {
        size /= 1024;
        i++;
      }
      if (i === 0) return size + ' B';
      return size.toFixed(1).replace(/\.0$/, '') + ' ' + units[i];
    },

    fbFormatTime(isoString) {
      if (!isoString) return '—';
      const date = new Date(isoString);
      if (isNaN(date.getTime())) return '—';
      const diff = Date.now() - date.getTime();
      if (diff < 60000) return 'just now';
      if (diff < 3600000) return Math.floor(diff / 60000) + 'm ago';
      if (diff < 86400000) return Math.floor(diff / 3600000) + 'h ago';
      return date.toLocaleDateString('en-US', { month: 'short', day: 'numeric', year: 'numeric' });
    },

    fbHighlightedContent() {
      if (!this.fbFileContent || this.fbFileBinary) return '';
      const ext = (this.fbFilePath || '').split('.').pop().toLowerCase();
      const langMap = {
        'js': 'javascript', 'mjs': 'javascript', 'cjs': 'javascript', 'jsx': 'javascript',
        'ts': 'typescript', 'tsx': 'typescript', 'go': 'go', 'py': 'python', 'rb': 'ruby',
        'rs': 'rust', 'java': 'java', 'c': 'c', 'h': 'c', 'cpp': 'cpp', 'cs': 'csharp',
        'css': 'css', 'scss': 'scss', 'html': 'xml', 'htm': 'xml', 'xml': 'xml',
        'json': 'json', 'yaml': 'yaml', 'yml': 'yaml', 'md': 'markdown',
        'sh': 'bash', 'bash': 'bash', 'sql': 'sql', 'swift': 'swift', 'kt': 'kotlin',
        'r': 'r', 'lua': 'lua', 'php': 'php',
      };
      const lang = langMap[ext] || '';
      const escaped = this.escapeHtml(this.fbFileContent);
      if (lang && typeof hljs !== 'undefined') {
        try {
          const result = hljs.highlight(this.fbFileContent, { language: lang, ignoreIllegals: true });
          return result.value;
        } catch (e) {
          return escaped;
        }
      }
      return escaped;
    },

    fbFileName() {
      if (!this.fbFilePath) return '';
      const parts = this.fbFilePath.replace(/\\/g, '/').split('/');
      return parts[parts.length - 1] || '';
    },

    // Bubble rendering
    // --- Activity Status Pills ---

    addActivityPill(label, state) {
        const now = Date.now();
        // Complete the current active pill
        const activePill = this.chatMessages.find(m => m.role === 'activity' && m.pillState === 'active');
        if (activePill) {
            const elapsed = Math.round((now - (this.currentPillStart || now)) / 1000);
            activePill.pillState = 'completed';
            activePill.duration = elapsed + 's';
        }
        // Push pill into chatMessages so it appears inline chronologically
        this.chatMessages.push({
            role: 'activity',
            content: label,
            originalLabel: label,
            pillState: state,
            duration: null,
            timestamp: new Date().toISOString()
        });
        this.currentPillStart = now;
        // Enforce stacking limit: max 10 completed pills
        const completed = this.chatMessages.filter(m => m.role === 'activity' && m.pillState === 'completed');
        if (completed.length > 10) {
            const idx = this.chatMessages.indexOf(completed[0]);
            this.chatMessages.splice(idx, 1);
        }
        this.$nextTick(() => this.scrollToBottom());
    },

    clearActivityPills() {
        this.chatMessages = this.chatMessages.filter(m => m.role !== 'activity');
        this.currentPillStart = null;
        this.clearStalenessTimer();
    },

    // --- Agent View ---

    trackAgentInvocation(block, label) {
        const tracker = window._ccAgentTracker;
        if (tracker) {
            this.agentInvocations = tracker.applyToolUse(this.agentInvocations, block, label);
        }
    },

    completeLastAgentInvocation(data) {
        const tracker = window._ccAgentTracker;
        if (tracker) {
            this.agentInvocations = tracker.applyToolResult(this.agentInvocations, data);
        }
    },

    finalizeAgentInvocations() {
        const tracker = window._ccAgentTracker;
        if (tracker) {
            this.agentInvocations = tracker.finalizeAll(this.agentInvocations);
        }
    },

    clearAgentInvocations() {
        this.agentInvocations = [];
        this.agentViewOpen = false;
    },

    extractToolContext(block) {
        const tracker = window._ccAgentTracker;
        return tracker ? tracker.extractToolContext(block) : (block.name || 'Tool');
    },

    resetStalenessTimer() {
        this.clearStalenessTimer();
        this.lastEventTime = Date.now();
        const stalePill = this.chatMessages.find(m => m.role === 'activity' && m.pillState === 'stale');
        if (stalePill) {
            stalePill.pillState = 'active';
            stalePill.content = stalePill.originalLabel;
        }
        this.stalenessTimer = setTimeout(() => {
            if (this.pendingQuestion) {
                const hasUnanswered = this.chatMessages.some(m => m.role === 'question' && !m.answered);
                if (!hasUnanswered) {
                    this.retryQuestion();
                } else {
                    const stuckExists = this.chatMessages.some(m => m.role === 'question_stuck');
                    if (!stuckExists) {
                        this.chatMessages.push({
                            id: 'question-stuck-' + Date.now(),
                            role: 'question_stuck',
                            timestamp: new Date().toISOString()
                        });
                        this.$nextTick(() => this.scrollToBottom(true));
                    }
                }
                return;
            }
            // A pending permission card means we're waiting on the user, not stalled.
            if (this.pendingPermission) return;
            const activePill = this.chatMessages.find(m => m.role === 'activity' && m.pillState === 'active');
            if (activePill) {
                const elapsed = Math.round((Date.now() - this.lastEventTime) / 1000);
                activePill.originalLabel = activePill.content;
                activePill.pillState = 'stale';
                activePill.content = `${activePill.content} — ${elapsed}s, may be stalled`;
            }
        }, 60000);
    },

    clearStalenessTimer() {
        if (this.stalenessTimer) {
            clearTimeout(this.stalenessTimer);
            this.stalenessTimer = null;
        }
    },

    resetHeartbeatTimer() {
        this.clearHeartbeatTimer();
        this.heartbeatTimer = setTimeout(() => {
            this.addActivityPill('Connection lost — reconnecting...', 'disconnected');
            this.clearStalenessTimer();
            // Trigger reconnect instead of just showing a message
            if (this.selectedSessionId && this.sessionSSE) {
                this.attemptSSEReconnect(this.selectedSessionId);
            }
        }, 30000);
    },

    clearHeartbeatTimer() {
        if (this.heartbeatTimer) {
            clearTimeout(this.heartbeatTimer);
            this.heartbeatTimer = null;
        }
    },

    bubbleClass(msg, idx) {
      const classes = [];
      if (msg.msg_type === 'text') {
        if (msg.command) {
          classes.push('assistant', 'command-response');
        } else {
          classes.push(msg.role);
        }
        if (idx === this.chatMessages.length - 1 && msg.role === 'assistant' && this.currentPendingPrompt) {
          classes.push('waiting');
        }
      } else {
        classes.push('tool');
      }
      return classes.join(' ');
    },

    bubbleHTML(msg) {
      const esc = (s) => s ? s.replace(/&/g,'&amp;').replace(/</g,'&lt;').replace(/>/g,'&gt;') : '';
      const time = `<span class="bubble-time">${esc(this.formatAbsoluteTime(msg.timestamp))}</span>`;

      if (msg.msg_type === 'text') {
        let imgHtml = '';
        if (msg.images && msg.images.length) {
          imgHtml = msg.images.map(img =>
            `<img src="${esc(img.preview)}" style="max-width:200px;max-height:150px;border-radius:6px;margin-bottom:4px;margin-right:4px;cursor:pointer;display:inline-block" onclick="window.open(this.src,'_blank')" title="${esc(img.filename)}">`
          ).join('');
        } else if (msg.imagePreview) {
          // backward compat: messages sent before this change
          imgHtml = `<img src="${msg.imagePreview}" style="max-width:200px;max-height:150px;border-radius:6px;margin-bottom:4px;cursor:pointer;display:block" onclick="window.open(this.src,'_blank')">`;
        }
        if ((msg.role === 'assistant' || msg.role === 'user' || msg.command) && typeof marked !== 'undefined') {
          const r = new marked.Renderer();
          r.link = function(href, title, text) {
            const h = typeof href === 'object' ? href.href : href;
            const t = typeof href === 'object' ? href.title : title;
            const tx = typeof href === 'object' ? href.text : text;
            const titleAttr = t ? ` title="${t}"` : '';
            return `<a href="${h}" target="_blank" rel="noopener noreferrer"${titleAttr}>${tx}</a>`;
          };
          let html = marked.parse(msg.content || '', { renderer: r, breaks: true });
          html = this.linkifyFilePaths(html);
          const eyebrow = msg.command ? `<div class="command-label">${esc(msg.command)}</div>` : '';
          let optionsHtml = '';
          if (msg.role === 'assistant') {
            const opts = this.extractOptions(msg.content);
            if (opts.length > 0) {
              optionsHtml = '<div class="option-buttons">' + opts.map(o => {
                const safe = o.text.replace(/&/g, '&amp;').replace(/"/g, '&quot;').replace(/</g, '&lt;').replace(/>/g, '&gt;');
                const display = o.label.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;');
                return `<button class="option-btn" data-option-send="${safe}">${display}</button>`;
              }).join('') + '</div>';
            }
          }
          return `${imgHtml}${eyebrow}<div class="markdown-content">${html}</div>${optionsHtml}${time}`;
        }
        return `${imgHtml}${esc(msg.content)}${time}`;
      }
      if (msg.msg_type === 'edit') {
        let diff = '';
        if (msg.old_string) diff += `<div class="diff-old">${esc(msg.old_string)}</div>`;
        if (msg.new_string) diff += `<div class="diff-new">${esc(msg.new_string)}</div>`;
        return `<div class="tool-label">Edit</div><div class="tool-filepath">${esc(msg.file_path)}</div><div class="diff-block">${diff}</div>${time}`;
      }
      if (msg.msg_type === 'write') {
        return `<div class="tool-label">Write</div><div class="tool-filepath">${esc(msg.file_path)}</div>${time}`;
      }
      if (msg.msg_type === 'bash') {
        let cmd = msg.command ? `<div class="bash-cmd">${esc(msg.command)}</div>` : '';
        return `<div class="tool-label">Bash</div><div>${esc(msg.content)}</div>${cmd}${time}`;
      }
      return `${esc(msg.content)}${time}`;
    },

    // Detect numbered/lettered options in assistant messages for the option selector UI.
    // Logic lives in option-selector.js (loaded as <script type="module">) for testability.
    extractOptions(content) {
      if (typeof window._ccExtractOptions === 'function') return window._ccExtractOptions(content);
      return [];
    },

    // Absolute time for chat bubbles (e.g. "12:06:32 PM").
    // Logic lives in bubble-time.js (loaded as <script type="module">) for testability.
    formatAbsoluteTime(dateStr) {
      if (typeof window._ccFormatAbsoluteTime === 'function') return window._ccFormatAbsoluteTime(dateStr);
      return '';
    },

    // Time formatting
    timeAgo(dateStr) {
      if (!dateStr) return '';
      const date = new Date(dateStr);
      if (isNaN(date.getTime())) return '';
      const seconds = Math.floor((Date.now() - date.getTime()) / 1000);
      if (seconds < 60) return 'just now';
      const minutes = Math.floor(seconds / 60);
      if (minutes < 60) return `${minutes}m ago`;
      const hours = Math.floor(minutes / 60);
      if (hours < 24) return `${hours}h ago`;
      return `${Math.floor(hours / 24)}d ago`;
    },

    escapeHtml(str) {
      if (!str) return '';
      return str.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;').replace(/'/g, '&#039;');
    },

    sanitizeHtml(html) {
      const allowed = new Set([
        'p', 'h1', 'h2', 'h3', 'h4', 'h5', 'h6',
        'ul', 'ol', 'li', 'a', 'strong', 'em', 'b', 'i',
        'code', 'pre', 'blockquote',
        'table', 'thead', 'tbody', 'tr', 'th', 'td',
        'img', 'br', 'hr', 'span', 'div', 'del', 'sup', 'sub'
      ]);
      return html
        .replace(/<\/?([a-zA-Z][a-zA-Z0-9]*)\b[^>]*>/g, (match, tag) => {
          if (!allowed.has(tag.toLowerCase())) return '';
          return match
            .replace(/\s+on\w+\s*=\s*("[^"]*"|'[^']*'|[^\s>]*)/gi, '')
            .replace(/\s+href\s*=\s*"javascript:[^"]*"/gi, '')
            .replace(/\s+href\s*=\s*'javascript:[^']*'/gi, '');
        });
    },

    getRenderer(filePath) {
      const name = filePath.split('/').pop();
      const ext = name.includes('.') ? name.split('.').pop().toLowerCase() : '';

      const extMap = {
        'md': { render: (c) => this.renderMarkdown(c), label: 'Markdown' },
        'mdx': { render: (c) => this.renderMarkdown(c), label: 'Markdown' },
        'json': { render: (c) => this.renderJSON(c), label: 'JSON' },
        'csv': { render: (c) => this.renderCSV(c, ','), label: 'CSV' },
        'tsv': { render: (c) => this.renderCSV(c, '\t'), label: 'TSV' },
        'html': { render: (c) => this.renderHTMLPreview(c), label: 'HTML' },
        'htm': { render: (c) => this.renderHTMLPreview(c), label: 'HTML' },
        'png': { render: (c, f) => this.renderImage(c, f), label: 'Image' },
        'jpg': { render: (c, f) => this.renderImage(c, f), label: 'Image' },
        'jpeg': { render: (c, f) => this.renderImage(c, f), label: 'Image' },
        'gif': { render: (c, f) => this.renderImage(c, f), label: 'Image' },
        'svg': { render: (c, f) => this.renderImage(c, f), label: 'SVG' },
        'webp': { render: (c, f) => this.renderImage(c, f), label: 'Image' },
        'ico': { render: (c, f) => this.renderImage(c, f), label: 'Image' },
        'bmp': { render: (c, f) => this.renderImage(c, f), label: 'Image' },
        // Video
        'mp4': { render: (c, f) => this.renderVideo(f), label: 'Video' },
        'webm': { render: (c, f) => this.renderVideo(f), label: 'Video' },
        'mov': { render: (c, f) => this.renderVideo(f), label: 'Video' },
        'avi': { render: (c, f) => this.renderVideo(f), label: 'Video' },
        'mkv': { render: (c, f) => this.renderVideo(f), label: 'Video' },
        'm4v': { render: (c, f) => this.renderVideo(f), label: 'Video' },
        // Audio
        'mp3': { render: (c, f) => this.renderAudio(f), label: 'Audio' },
        'wav': { render: (c, f) => this.renderAudio(f), label: 'Audio' },
        'ogg': { render: (c, f) => this.renderAudio(f), label: 'Audio' },
        'm4a': { render: (c, f) => this.renderAudio(f), label: 'Audio' },
        'flac': { render: (c, f) => this.renderAudio(f), label: 'Audio' },
        'aac': { render: (c, f) => this.renderAudio(f), label: 'Audio' },
        'wma': { render: (c, f) => this.renderAudio(f), label: 'Audio' },
      };

      const codeExts = [
        'py', 'go', 'js', 'ts', 'jsx', 'tsx', 'rb', 'java', 'rs', 'css', 'scss',
        'sh', 'bash', 'zsh', 'sql', 'yaml', 'yml', 'toml', 'xml', 'c', 'cpp',
        'h', 'hpp', 'swift', 'kt', 'lua', 'r', 'php', 'pl', 'ex', 'erl', 'hs',
        'scala', 'clj', 'dart', 'vim', 'dockerfile'
      ];
      const langMap = {
        'py': 'python', 'js': 'javascript', 'ts': 'typescript', 'rb': 'ruby',
        'rs': 'rust', 'sh': 'bash', 'bash': 'bash', 'zsh': 'bash',
        'yml': 'yaml', 'kt': 'kotlin', 'ex': 'elixir', 'erl': 'erlang',
        'hs': 'haskell', 'clj': 'clojure', 'hpp': 'cpp', 'h': 'c',
        'jsx': 'javascript', 'tsx': 'typescript', 'scss': 'scss',
        'pl': 'perl', 'dockerfile': 'dockerfile'
      };

      if (extMap[ext]) return extMap[ext];

      if (codeExts.includes(ext)) {
        const lang = langMap[ext] || ext;
        return { render: (c) => this.renderCode(c, lang), label: lang.charAt(0).toUpperCase() + lang.slice(1) };
      }

      const filenameMap = {
        'Dockerfile': { lang: 'dockerfile', label: 'Dockerfile' },
        'Makefile': { lang: 'makefile', label: 'Makefile' },
        'Gemfile': { lang: 'ruby', label: 'Ruby' },
        'Rakefile': { lang: 'ruby', label: 'Ruby' },
        'Vagrantfile': { lang: 'ruby', label: 'Ruby' },
        'Procfile': { lang: 'yaml', label: 'YAML' },
        '.gitignore': { lang: 'plaintext', label: 'Git Ignore' },
        '.env': { lang: 'bash', label: 'Env' },
        '.dockerignore': { lang: 'plaintext', label: 'Docker Ignore' },
      };
      if (filenameMap[name]) {
        const fm = filenameMap[name];
        return { render: (c) => this.renderCode(c, fm.lang), label: fm.label };
      }

      return { render: (c) => this.renderPlainText(c), label: '' };
    },

    renderCode(content, language) {
      if (!content) return '<pre class="code-viewer"><code></code></pre>';

      let highlighted;
      let detectedLang = language || '';

      if (typeof hljs !== 'undefined') {
        try {
          if (language && language !== 'plaintext') {
            const result = hljs.highlight(content, { language, ignoreIllegals: true });
            highlighted = result.value;
            detectedLang = result.language || language;
          } else if (language === 'plaintext') {
            highlighted = this.escapeHtml(content);
          } else {
            const result = hljs.highlightAuto(content);
            highlighted = result.value;
            detectedLang = result.language || '';
          }
        } catch (e) {
          highlighted = this.escapeHtml(content);
        }
      } else {
        highlighted = this.escapeHtml(content);
      }

      const lines = highlighted.split('\n');
      const lineHtml = lines.map(line => '<span class="line">' + (line || ' ') + '</span>').join('');

      const badge = detectedLang ? '<span class="language-badge">' + this.escapeHtml(detectedLang) + '</span>' : '';

      return '<div class="code-viewer-wrapper">' + badge +
        '<pre class="code-viewer"><code>' + lineHtml + '</code></pre></div>';
    },

    renderPlainText(content) {
      if (!content) return '<pre class="full-file-content-pre"></pre>';
      return '<pre class="full-file-content-pre">' + this.escapeHtml(content) + '</pre>';
    },

    renderMarkdown(content) {
      if (!content) return '<div class="markdown-content"></div>';

      if (typeof marked === 'undefined') return this.renderPlainText(content);

      const renderer = new marked.Renderer();
      const self = this;
      renderer.link = function(href, title, text) {
        const h = typeof href === 'object' ? href.href : href;
        const t = typeof href === 'object' ? href.title : title;
        const tx = typeof href === 'object' ? href.text : text;
        const titleAttr = t ? ` title="${self.escapeHtml(t)}"` : '';
        return `<a href="${self.escapeHtml(h)}" target="_blank" rel="noopener noreferrer"${titleAttr}>${tx}</a>`;
      };
      renderer.code = function(code, language) {
        const text = typeof code === 'object' ? code.text : code;
        const lang = typeof code === 'object' ? code.lang : language;
        if (typeof hljs !== 'undefined' && lang) {
          try {
            return '<pre><code class="hljs">' + hljs.highlight(text, { language: lang, ignoreIllegals: true }).value + '</code></pre>';
          } catch (e) {}
        }
        return '<pre><code>' + self.escapeHtml(text) + '</code></pre>';
      };

      const html = marked.parse(content, { renderer, breaks: true });
      return '<div class="markdown-content">' + this.sanitizeHtml(html) + '</div>';
    },

    renderJSON(content) {
      if (!content) return '<div class="json-tree"></div>';

      let parsed;
      try {
        parsed = JSON.parse(content);
      } catch (e) {
        return this.renderCode(content, 'json');
      }

      const topLevelCount = Array.isArray(parsed) ? parsed.length :
        (typeof parsed === 'object' && parsed !== null) ? Object.keys(parsed).length : 0;
      const defaultExpanded = topLevelCount < 100;

      return '<div class="json-tree">' + this.buildJSONTree(parsed, null, 0, defaultExpanded) + '</div>';
    },

    buildJSONTree(value, key, depth, expanded) {
      const esc = (s) => this.escapeHtml(String(s));
      const keyPrefix = key !== null ? '<span class="json-key">' + esc(key) + '</span>: ' : '';
      const indent = depth * 16;

      if (value === null) {
        return '<div class="json-line" style="padding-left:' + indent + 'px">' + keyPrefix + '<span class="json-null">null</span></div>';
      }
      if (typeof value === 'boolean') {
        return '<div class="json-line" style="padding-left:' + indent + 'px">' + keyPrefix + '<span class="json-boolean">' + value + '</span></div>';
      }
      if (typeof value === 'number') {
        return '<div class="json-line" style="padding-left:' + indent + 'px">' + keyPrefix + '<span class="json-number">' + value + '</span></div>';
      }
      if (typeof value === 'string') {
        return '<div class="json-line" style="padding-left:' + indent + 'px">' + keyPrefix + '<span class="json-string">"' + esc(value) + '"</span></div>';
      }

      const isArray = Array.isArray(value);
      const entries = isArray ? value.map((v, i) => [i, v]) : Object.entries(value);
      const open = isArray ? '[' : '{';
      const close = isArray ? ']' : '}';
      const shouldExpand = expanded && depth < 5;
      const id = 'jt-' + Math.random().toString(36).substr(2, 8);

      let html = '<div class="json-line" style="padding-left:' + indent + 'px">';
      html += '<span class="json-toggle" onclick="var el=document.getElementById(\'' + id + '\');var t=this;if(el.style.display===\'none\'){el.style.display=\'block\';t.textContent=\'▼\'}else{el.style.display=\'none\';t.textContent=\'▶\'}">' + (shouldExpand ? '▼' : '▶') + '</span> ';
      html += keyPrefix + '<span class="json-bracket">' + open + '</span>';
      html += ' <span class="json-count">' + entries.length + (isArray ? ' items' : ' keys') + '</span>';
      html += '</div>';

      html += '<div id="' + id + '" style="display:' + (shouldExpand ? 'block' : 'none') + '">';
      for (const [k, v] of entries) {
        html += this.buildJSONTree(v, isArray ? null : k, depth + 1, shouldExpand);
      }
      html += '<div class="json-line" style="padding-left:' + indent + 'px"><span class="json-bracket">' + close + '</span></div>';
      html += '</div>';

      return html;
    },

    renderCSV(content, delimiter) {
      if (!content) return '<div class="csv-table-wrapper"></div>';

      const lines = content.split('\n').filter(l => l.trim());
      if (lines.length === 0) return this.renderPlainText(content);

      const parseLine = (line, delim) => {
        const fields = [];
        let current = '';
        let inQuotes = false;
        for (let i = 0; i < line.length; i++) {
          const ch = line[i];
          if (inQuotes) {
            if (ch === '"' && line[i + 1] === '"') {
              current += '"';
              i++;
            } else if (ch === '"') {
              inQuotes = false;
            } else {
              current += ch;
            }
          } else {
            if (ch === '"') {
              inQuotes = true;
            } else if (ch === delim) {
              fields.push(current);
              current = '';
            } else {
              current += ch;
            }
          }
        }
        fields.push(current);
        return fields;
      };

      const rows = lines.map(l => parseLine(l, delimiter));

      if (rows.length > 1) {
        const headerLen = rows[0].length;
        const badRows = rows.filter(r => Math.abs(r.length - headerLen) / headerLen > 0.2).length;
        if (badRows > rows.length * 0.2) {
          return this.renderCode(content, delimiter === '\t' ? 'tsv' : 'csv');
        }
      }

      const esc = (s) => this.escapeHtml(s);
      let html = '<div class="csv-table-wrapper"><table class="csv-table">';

      html += '<thead><tr>';
      for (const cell of rows[0]) {
        html += '<th>' + esc(cell) + '</th>';
      }
      html += '</tr></thead>';

      html += '<tbody>';
      for (let i = 1; i < rows.length; i++) {
        html += '<tr>';
        for (const cell of rows[i]) {
          html += '<td>' + esc(cell) + '</td>';
        }
        html += '</tr>';
      }
      html += '</tbody></table></div>';

      return html;
    },

    renderImage(content, filePath) {
      const fileName = filePath.split('/').pop();
      const ext = fileName.split('.').pop().toLowerCase();

      // SVG: keep inline rendering (works well as text)
      if (ext === 'svg') {
        if (!content) return '<div class="image-preview">No image data</div>';
        const src = 'data:image/svg+xml;charset=utf-8,' + encodeURIComponent(content);
        return '<div class="image-preview">' +
          '<img src="' + src + '" alt="' + this.escapeHtml(fileName) + '">' +
          '<div class="image-filename">' + this.escapeHtml(fileName) + '</div>' +
          '</div>';
      }

      // All other images: use raw endpoint
      const params = new URLSearchParams({ path: filePath, session_id: this.selectedSessionId, key: this.apiKey });
      const src = '/api/files/raw?' + params.toString();
      return '<div class="image-preview">' +
        '<img src="' + this.escapeHtml(src) + '" alt="' + this.escapeHtml(fileName) + '">' +
        '<div class="image-filename">' + this.escapeHtml(fileName) + '</div>' +
        '</div>';
    },

    renderVideo(filePath) {
      const fileName = filePath.split('/').pop();
      const params = new URLSearchParams({ path: filePath, session_id: this.selectedSessionId, key: this.apiKey });
      const src = '/api/files/raw?' + params.toString();
      return '<div class="video-preview">' +
        '<video controls preload="metadata" src="' + this.escapeHtml(src) + '">' +
          'Your browser cannot play this video format.' +
        '</video>' +
        '<div class="media-filename">' + this.escapeHtml(fileName) + '</div>' +
        '</div>';
    },

    renderAudio(filePath) {
      const fileName = filePath.split('/').pop();
      const params = new URLSearchParams({ path: filePath, session_id: this.selectedSessionId, key: this.apiKey });
      const src = '/api/files/raw?' + params.toString();
      return '<div class="audio-preview">' +
        '<audio controls preload="metadata" src="' + this.escapeHtml(src) + '">' +
          'Your browser cannot play this audio format.' +
        '</audio>' +
        '<div class="media-filename">' + this.escapeHtml(fileName) + '</div>' +
        '</div>';
    },

    async loadScheduledTasks() {
        try {
            const res = await fetch('/api/tasks', {
                headers: { 'Authorization': 'Bearer ' + this.apiKey }
            });
            if (res.ok) this.scheduledTasks = await res.json();
        } catch (err) {
            console.error('Failed to load tasks:', err);
        }
    },

    openTaskModal(task) {
        if (task) {
            this.editingTask = task;
            this.taskForm = {
                name: task.name, task_type: task.task_type, command: task.command,
                working_directory: task.working_directory, cron_expression: task.cron_expression,
                session_id: task.session_id || '', model: task.model || ''
            };
            this.loadTaskRuns(task.id);
        } else {
            this.editingTask = null;
            this.taskRuns = [];
            this.taskForm = { name: '', task_type: 'shell', command: '', working_directory: '', cron_expression: '', session_id: '', model: '' };
        }
        this.taskFormErrors = '';
        this.taskModalOpen = true;
    },

    async saveTask() {
        this.taskLoading = true;
        this.taskFormErrors = '';
        try {
            const method = this.editingTask ? 'PUT' : 'POST';
            const url = this.editingTask ? '/api/tasks/' + this.editingTask.id : '/api/tasks';
            const body = { ...this.taskForm };
            if (this.editingTask) body.enabled = this.editingTask.enabled;
            const res = await fetch(url, {
                method,
                headers: { 'Content-Type': 'application/json', 'Authorization': 'Bearer ' + this.apiKey },
                body: JSON.stringify(body)
            });
            if (!res.ok) {
                const data = await res.json();
                this.taskFormErrors = data.error || 'Failed to save';
                return;
            }
            this.taskModalOpen = false;
            await this.loadScheduledTasks();
        } catch (err) {
            this.taskFormErrors = err.message;
        } finally {
            this.taskLoading = false;
        }
    },

    async deleteTask(taskId) {
        if (!confirm('Delete this scheduled task?')) return;
        try {
            await fetch('/api/tasks/' + taskId, {
                method: 'DELETE',
                headers: { 'Authorization': 'Bearer ' + this.apiKey }
            });
            if (this.selectedTask && this.selectedTask.id === taskId) {
                this.selectedTask = null;
                this.taskRuns = [];
            }
            await this.loadScheduledTasks();
        } catch (err) {
            console.error('Failed to delete task:', err);
        }
    },

    async toggleTaskEnabled(task) {
        try {
            await fetch('/api/tasks/' + task.id, {
                method: 'PUT',
                headers: { 'Content-Type': 'application/json', 'Authorization': 'Bearer ' + this.apiKey },
                body: JSON.stringify({
                    name: task.name, task_type: task.task_type, command: task.command,
                    working_directory: task.working_directory, cron_expression: task.cron_expression,
                    enabled: !task.enabled, model: task.model || ''
                })
            });
            await this.loadScheduledTasks();
        } catch (err) {
            console.error('Failed to toggle task:', err);
        }
    },

    async selectTask(task) {
        this.openTaskModal(task);
    },

    async openTaskRunSession(run) {
        if (!run.session_id) return;
        this.taskModalOpen = false;
        // Refresh the sidebar so a session the scheduler just spawned is present.
        await this.pollState();
        this.selectSession(run.session_id);
    },

    async loadTaskRuns(taskId) {
        this.taskRunsLoading = true;
        try {
            const res = await fetch('/api/tasks/' + taskId + '/runs', {
                headers: { 'Authorization': 'Bearer ' + this.apiKey }
            });
            if (res.ok) this.taskRuns = await res.json();
        } catch (err) {
            console.error('Failed to load runs:', err);
        } finally {
            this.taskRunsLoading = false;
        }
    },

    async triggerTask(taskId) {
        try {
            await fetch('/api/tasks/' + taskId + '/trigger', {
                method: 'POST',
                headers: { 'Authorization': 'Bearer ' + this.apiKey }
            });
            this.toast('Task queued for execution');
            setTimeout(() => {
                this.loadScheduledTasks();
                if (this.selectedTask && this.selectedTask.id === taskId) this.loadTaskRuns(taskId);
            }, 2000);
        } catch (err) {
            console.error('Failed to trigger task:', err);
        }
    },

    formatCron(expr) {
        const presets = {
            '* * * * *': 'Every minute', '*/5 * * * *': 'Every 5 min',
            '*/15 * * * *': 'Every 15 min', '0 * * * *': 'Hourly',
            '0 */2 * * *': 'Every 2 hours', '0 0 * * *': 'Daily midnight',
            '0 9 * * *': 'Daily 9 AM', '0 9 * * 1-5': 'Weekdays 9 AM',
            '0 0 * * 0': 'Weekly Sunday', '0 0 1 * *': 'Monthly 1st',
        };
        return presets[expr] || expr;
    },

    formatRelativeTime(dateStr) {
        if (!dateStr) return 'never';
        const date = new Date(dateStr.endsWith('Z') ? dateStr : dateStr + 'Z');
        const now = new Date();
        const diff = now - date;
        const mins = Math.floor(diff / 60000);
        if (mins < 1) return 'just now';
        if (mins < 60) return mins + 'm ago';
        const hrs = Math.floor(mins / 60);
        if (hrs < 24) return hrs + 'h ago';
        return Math.floor(hrs / 24) + 'd ago';
    },

    // Workflow methods
    async loadWorkflows() {
        try {
            const res = await fetch('/api/workflows', {
                headers: { 'Authorization': 'Bearer ' + this.apiKey }
            });
            if (res.ok) this.workflows = await res.json() || [];
        } catch (err) {
            console.error('Failed to load workflows:', err);
        }
    },

    openWorkflowModal(workflow) {
        if (workflow) {
            this.editingWorkflow = workflow;
            this.workflowLoading = true;
            fetch('/api/workflows/' + workflow.id, {
                headers: { 'Authorization': 'Bearer ' + this.apiKey }
            }).then(r => r.json()).then(data => {
                this.workflowForm = {
                    name: data.workflow.name,
                    description: data.workflow.description || '',
                    steps: (data.steps || []).map((s, i, arr) => ({
                        name: s.name, prompt: s.prompt, step_order: s.step_order,
                        max_retries: s.max_retries, timeout_seconds: s.timeout_seconds,
                        on_success_index: s.on_success ? arr.findIndex(x => x.id === s.on_success) : null,
                        on_failure_index: s.on_failure ? arr.findIndex(x => x.id === s.on_failure) : null
                    }))
                };
                this.workflowLoading = false;
            });
        } else {
            this.editingWorkflow = null;
            this.workflowForm = { name: '', description: '', steps: [] };
        }
        this.workflowFormErrors = '';
        this.workflowModalOpen = true;
    },

    addWorkflowStep() {
        const steps = this.workflowForm.steps;
        const newIndex = steps.length;
        if (newIndex > 0) {
            steps[newIndex - 1].on_success_index = newIndex;
        }
        steps.push({
            name: 'Step ' + (newIndex + 1), prompt: '', step_order: newIndex,
            max_retries: 0, timeout_seconds: 0, on_success_index: null, on_failure_index: null
        });
    },

    removeWorkflowStep(index) {
        const steps = this.workflowForm.steps;
        steps.splice(index, 1);
        steps.forEach((s, i) => {
            s.step_order = i;
            if (s.on_success_index === index) s.on_success_index = null;
            else if (s.on_success_index !== null && s.on_success_index > index) s.on_success_index--;
            if (s.on_failure_index === index) s.on_failure_index = null;
            else if (s.on_failure_index !== null && s.on_failure_index > index) s.on_failure_index--;
        });
    },

    async saveWorkflow() {
        this.workflowLoading = true;
        this.workflowFormErrors = '';
        try {
            const method = this.editingWorkflow ? 'PUT' : 'POST';
            const url = this.editingWorkflow ? '/api/workflows/' + this.editingWorkflow.id : '/api/workflows';
            const res = await fetch(url, {
                method,
                headers: { 'Content-Type': 'application/json', 'Authorization': 'Bearer ' + this.apiKey },
                body: JSON.stringify(this.workflowForm)
            });
            if (!res.ok) {
                const data = await res.json();
                this.workflowFormErrors = data.error || 'Failed to save';
                return;
            }
            this.workflowModalOpen = false;
            await this.loadWorkflows();
        } catch (err) {
            this.workflowFormErrors = err.message;
        } finally {
            this.workflowLoading = false;
        }
    },

    async deleteWorkflow(id) {
        if (!confirm('Delete this workflow?')) return;
        await fetch('/api/workflows/' + id, {
            method: 'DELETE',
            headers: { 'Authorization': 'Bearer ' + this.apiKey }
        });
        await this.loadWorkflows();
    },

    async runWorkflow(workflowId, sessionId) {
        try {
            const res = await fetch('/api/workflows/' + workflowId + '/run', {
                method: 'POST',
                headers: { 'Content-Type': 'application/json', 'Authorization': 'Bearer ' + this.apiKey },
                body: JSON.stringify({ session_id: sessionId })
            });
            if (!res.ok) {
                const data = await res.json();
                alert(data.error || 'Failed to start workflow');
                return;
            }
            const run = await res.json();
            this.activeWorkflowRun = run;
            this.connectWorkflowRunSSE(run.id);
        } catch (err) {
            alert('Failed to start workflow: ' + err.message);
        }
    },

    // Workflow progress / SSE methods
    connectWorkflowRunSSE(runId) {
        if (this.workflowRunSSE) this.workflowRunSSE.close();
        this.workflowRunSSE = new EventSource('/api/workflow-runs/' + runId + '/stream?token=' + this.apiKey);
        this.workflowRunSSE.onmessage = (event) => {
            try {
                const data = JSON.parse(event.data);
                if (data.type === 'heartbeat') return;
                this.handleWorkflowRunEvent(data);
            } catch (e) {}
        };
    },

    handleWorkflowRunEvent(data) {
        if (data.type === 'run_completed' || data.type === 'run_failed' || data.type === 'run_cancelled') {
            if (this.activeWorkflowRun) this.activeWorkflowRun.status = data.status || data.type.replace('run_', '');
            if (this.workflowRunSSE) { this.workflowRunSSE.close(); this.workflowRunSSE = null; }
            this.loadActiveWorkflowRun();
        }
        if (data.type === 'run_paused' && this.activeWorkflowRun) {
            this.activeWorkflowRun.status = 'paused';
        }
        if (data.type === 'step_started' || data.type === 'step_completed' || data.type === 'step_failed') {
            this.loadActiveWorkflowRun();
        }
    },

    async loadActiveWorkflowRun() {
        if (!this.selectedSessionId) return;
        try {
            const res = await fetch('/api/workflow-runs?session_id=' + this.selectedSessionId, {
                headers: { 'Authorization': 'Bearer ' + this.apiKey }
            });
            if (!res.ok) return;
            const runs = await res.json();
            const active = runs && runs.find(r => ['pending','running','paused'].includes(r.status));
            if (active) {
                this.activeWorkflowRun = active;
                const detailRes = await fetch('/api/workflow-runs/' + active.id, {
                    headers: { 'Authorization': 'Bearer ' + this.apiKey }
                });
                if (detailRes.ok) {
                    const detail = await detailRes.json();
                    this.workflowRunSteps = detail.steps || [];
                }
                if (!this.workflowRunSSE) this.connectWorkflowRunSSE(active.id);
            } else {
                this.activeWorkflowRun = null;
                this.workflowRunSteps = [];
            }
        } catch (err) {
            console.error('Failed to load workflow run:', err);
        }
    },

    async pauseWorkflowRun() {
        if (!this.activeWorkflowRun) return;
        await fetch('/api/workflow-runs/' + this.activeWorkflowRun.id + '/pause', {
            method: 'POST', headers: { 'Authorization': 'Bearer ' + this.apiKey }
        });
    },

    async resumeWorkflowRun() {
        if (!this.activeWorkflowRun) return;
        await fetch('/api/workflow-runs/' + this.activeWorkflowRun.id + '/resume', {
            method: 'POST', headers: { 'Authorization': 'Bearer ' + this.apiKey }
        });
        this.connectWorkflowRunSSE(this.activeWorkflowRun.id);
    },

    async cancelWorkflowRun() {
        if (!this.activeWorkflowRun || !confirm('Cancel this workflow run?')) return;
        await fetch('/api/workflow-runs/' + this.activeWorkflowRun.id + '/cancel', {
            method: 'POST', headers: { 'Authorization': 'Bearer ' + this.apiKey }
        });
    },

    // Pipeline run methods
    async loadPipelineRuns() {
        try {
            const res = await fetch('/api/pipeline-runs', {
                headers: { 'Authorization': 'Bearer ' + this.apiKey }
            });
            if (res.ok) {
                const dbRuns = await res.json() || [];
                const toolRuns = this.toolWorkflowRuns.map(r => ({
                    id: 'twf_' + r.run_id,
                    _tool_run_id: r.run_id,
                    name: r._sessionName || 'Agent Pipeline',
                    status: r.status || 'running',
                    _isToolWorkflow: true,
                    _sessionId: r._sessionId,
                }));
                const merged = [...toolRuns, ...dbRuns];
                const order = { running: 0, stale: 1, failed: 2, completed: 3, cancelled: 4 };
                merged.sort((a, b) => (order[a.status] ?? 9) - (order[b.status] ?? 9));
                this.pipelineRuns = merged;
            }
            this.schedulePipelineRunPoll();
        } catch (err) {
            console.error('Failed to load pipeline runs:', err);
        }
    },

    syncToolWorkflowToSidebar(snapshot) {
        const syntheticId = 'twf_' + snapshot.run_id;
        const existing = this.pipelineRuns.findIndex(r => r.id === syntheticId);
        const entry = {
            id: syntheticId,
            _tool_run_id: snapshot.run_id,
            name: snapshot._sessionName || 'Agent Pipeline',
            status: snapshot.status || 'running',
            _isToolWorkflow: true,
            _sessionId: snapshot._sessionId,
        };
        const next = this.pipelineRuns.slice();
        if (existing >= 0) {
            next[existing] = entry;
        } else {
            next.unshift(entry);
        }
        const order = { running: 0, stale: 1, failed: 2, completed: 3, cancelled: 4 };
        next.sort((a, b) => (order[a.status] ?? 9) - (order[b.status] ?? 9));
        this.pipelineRuns = next;
        this.pipelineRunsExpanded = true;
        // No auto-select: the detail view now takes over the chat pane, so it
        // only opens on an explicit click (sidebar row or compact bar).
        if (this.selectedToolWorkflowRunId === snapshot.run_id) {
            this.$nextTick(() => {
                const el = document.getElementById('tool-workflow-detail-scroll');
                if (el) el.scrollTop = el.scrollHeight;
            });
        }
    },

    selectToolWorkflowRun(runId, sessionId) {
        if (sessionId && sessionId !== this.selectedSessionId) {
            this.selectSession(sessionId);
        }
        this.selectedPipelineRun = null;
        this.pipelineRunItems = [];
        this.clearPipelineRunDetailPoll();
        this.selectedToolWorkflowRunId = runId;
        this.$nextTick(() => {
            const el = document.getElementById('tool-workflow-detail-scroll');
            if (el) el.scrollTop = el.scrollHeight;
        });
    },

    getSelectedToolWorkflowRun() {
        if (!this.selectedToolWorkflowRunId) return null;
        return this.toolWorkflowRuns.find(r => r.run_id === this.selectedToolWorkflowRunId) || null;
    },

    // Periodic staleness check: mark tool workflow runs as stale if no update
    // received within 10 minutes (matches server-side WorkflowRunStaleAfter).
    checkWorkflowRunStaleness() {
        const staleAfterMs = 10 * 60 * 1000; // 10 minutes
        const now = Date.now();
        let changed = false;
        this.toolWorkflowRuns = this.toolWorkflowRuns.map(r => {
            if (r.status !== 'running') return r;
            if (r._lastUpdated && (now - r._lastUpdated) > staleAfterMs) {
                changed = true;
                return { ...r, status: 'stale' };
            }
            return r;
        });
        if (changed) this.loadPipelineRuns();
    },

    // Interrupt one workflow subagent. Shows inline status (last-known activity)
    // for 3s, then re-enables the button.
    async interruptWorkflowAgent(runId, agentId) {
        if (!runId || !agentId) return;
        const set = (v) => { this.agentInterrupt = { ...this.agentInterrupt, [agentId]: v }; };
        set({ busy: true });
        let state = {};
        try {
            const resp = await fetch('/api/workflows/' + encodeURIComponent(runId) + '/agents/' + encodeURIComponent(agentId) + '/interrupt', {
                method: 'POST',
                headers: { 'Authorization': 'Bearer ' + this.apiKey, 'Content-Type': 'application/json' },
                body: JSON.stringify({ reason: 'User triggered' })
            });
            if (resp.ok) {
                state = { busy: false, message: window._ccInterruptStatusText(await resp.json()) };
            } else {
                state = { busy: false, error: true, message: 'Interrupt failed (' + resp.status + ')' };
            }
        } catch (err) {
            state = { busy: false, error: true, message: 'Interrupt error: ' + err.message };
        }
        set(state);
        setTimeout(() => {
            if (this.agentInterrupt[agentId]?.message === state.message) set({ busy: false });
        }, 3000);
    },

    // Expandable transcript detail panel for one workflow agent.
    // agentDetail[agentId] = { open, loading, error, partial, missing, data, tab }
    async toggleAgentDetail(runId, agentId) {
        if (!runId || !agentId) return;
        const cur = this.agentDetail[agentId] || {};
        const set = (v) => { this.agentDetail = { ...this.agentDetail, [agentId]: { ...(this.agentDetail[agentId] || {}), ...v } }; };
        if (cur.open) { set({ open: false }); return; }
        set({ open: true, tab: cur.tab || 'tool-trace' });
        if (cur.data || cur.loading) return;
        await this.loadAgentDetail(runId, agentId);
    },

    async loadAgentDetail(runId, agentId) {
        const set = (v) => { this.agentDetail = { ...this.agentDetail, [agentId]: { ...(this.agentDetail[agentId] || {}), ...v } }; };
        set({ loading: true, error: null, missing: false, partial: false });
        const r = await window._ccTranscriptViewer.fetchAgentTranscript(fetch.bind(window), this.apiKey, runId, agentId);
        set({ loading: false, error: r.error, partial: r.partial, missing: !r.error && !r.data, data: r.data });
    },

    setAgentDetailTab(agentId, tab) {
        this.agentDetail = { ...this.agentDetail, [agentId]: { ...(this.agentDetail[agentId] || {}), tab } };
    },

    // Force kill a session's process (for stuck tool workflow runs).
    async forceKillSession(sessionId) {
        if (!sessionId) return;
        try {
            const resp = await fetch('/api/sessions/' + sessionId + '/kill', {
                method: 'POST',
                headers: { 'Authorization': 'Bearer ' + this.apiKey }
            });
            if (resp.ok) {
                // Mark all tool workflow runs from this session as cancelled
                this.toolWorkflowRuns = this.toolWorkflowRuns.map(r => {
                    if (r._sessionId === sessionId && (r.status === 'running' || r.status === 'stale')) {
                        return { ...r, status: 'cancelled' };
                    }
                    return r;
                });
                this.loadPipelineRuns();
            }
        } catch (err) {
            console.error('Failed to force kill session:', err);
        }
    },

    // Whether the pipeline run detail view has taken over the chat pane
    // (same takeover pattern as selecting a session from the session list).
    pipelineRunViewActive() {
        return window._ccPipelineRunViewActive(this.selectedPipelineRun, this.selectedToolWorkflowRunId);
    },

    closePipelineRunView() {
        this.selectedPipelineRun = null;
        this.pipelineRunItems = [];
        this.clearPipelineRunDetailPoll();
        this.selectedToolWorkflowRunId = null;
    },

    pipelineStatusLabel(status) {
        const labels = {
            running: '⟳ running', completed: '✓ done', failed: '✕ failed',
            cancelled: '⊘ cancelled', paused: '⏸ paused', stale: '⚠ stale'
        };
        return labels[status] || status || '';
    },

    schedulePipelineRunPoll() {
        if (this.pipelineRunPollTimer) clearTimeout(this.pipelineRunPollTimer);
        const hasActive = this.pipelineRuns.some(r => r.status === 'running');
        if (hasActive) {
            this.pipelineRunPollTimer = setTimeout(() => this.loadPipelineRuns(), 3000);
        }
    },

    async loadPipelineRunDetail(runId) {
        this.clearPipelineRunDetailPoll();
        try {
            const res = await fetch('/api/pipeline-runs/' + runId, {
                headers: { 'Authorization': 'Bearer ' + this.apiKey }
            });
            if (res.ok) {
                const data = await res.json();
                this.selectedPipelineRun = data.run;
                this.pipelineRunItems = data.items || [];
                // Live-updating log while running; final log once finished
                if (window._ccShouldPollPipelineRunDetail(data.run)) {
                    this.pipelineRunDetailPollTimer = setTimeout(() => this.loadPipelineRunDetail(runId), 2000);
                }
            }
        } catch (err) {
            console.error('Failed to load pipeline run detail:', err);
        }
    },

    clearPipelineRunDetailPoll() {
        if (this.pipelineRunDetailPollTimer) {
            clearTimeout(this.pipelineRunDetailPollTimer);
            this.pipelineRunDetailPollTimer = null;
        }
    },

    async clearFinishedPipelineRuns() {
        try {
            await fetch('/api/pipeline-runs/clear-finished', {
                method: 'POST',
                headers: { 'Authorization': 'Bearer ' + this.apiKey }
            });
            if (this.selectedPipelineRun && this.selectedPipelineRun.status !== 'running') {
                this.selectedPipelineRun = null;
                this.pipelineRunItems = [];
                this.clearPipelineRunDetailPoll();
            }
            this.toolWorkflowRuns = this.toolWorkflowRuns.filter(r => r.status === 'running');
            if (this.selectedToolWorkflowRunId && !this.toolWorkflowRuns.find(r => r.run_id === this.selectedToolWorkflowRunId)) {
                this.selectedToolWorkflowRunId = null;
            }
            await this.loadPipelineRuns();
        } catch (err) {
            console.error('Failed to clear finished pipeline runs:', err);
        }
    },

    async refreshPipelineRuns() {
        try {
            const res = await fetch('/api/pipeline-runs/refresh', {
                method: 'POST',
                headers: { 'Authorization': 'Bearer ' + this.apiKey }
            });
            if (res.ok) {
                const results = await res.json() || [];
                // Merge DB runs from refresh with tool workflow runs
                const dbRuns = results.map(r => r.run);
                const toolRuns = this.toolWorkflowRuns.map(r => ({
                    id: 'twf_' + r.run_id,
                    _tool_run_id: r.run_id,
                    name: r._sessionName || 'Agent Pipeline',
                    status: r.status || 'running',
                    _isToolWorkflow: true,
                    _sessionId: r._sessionId,
                }));
                const merged = [...toolRuns, ...dbRuns];
                const order = { running: 0, stale: 1, failed: 2, completed: 3, cancelled: 4 };
                merged.sort((a, b) => (order[a.status] ?? 9) - (order[b.status] ?? 9));
                this.pipelineRuns = merged;
                // If currently viewing a DB-backed pipeline run detail, refresh it too
                if (this.selectedPipelineRun && !this.selectedToolWorkflowRunId) {
                    const match = results.find(r => r.run.id === this.selectedPipelineRun.id);
                    if (match) {
                        this.selectedPipelineRun = match.run;
                        this.pipelineRunItems = match.items || [];
                    }
                }
                this.toast('Pipeline runs refreshed');
            }
        } catch (err) {
            console.error('Failed to refresh pipeline runs:', err);
            this.toast('Failed to refresh pipeline runs', 4000, 'error');
        }
    },

    getSessionName(sessionId) {
        const sess = this.sessions.find(s => s.id === sessionId);
        return sess ? sess.name : '';
    },
    linkifyFilePaths(html) {
      const re = /(<a\s[^>]*>[\s\S]*?<\/a>|<[^>]+>)|(\/(?:tmp|var|Users|home)\/[^\s<"'`,;)}\]]+\.html)\b/g;
      return html.replace(re, (match, tag, path) => {
        if (tag) return match;
        const escaped = path.replace(/'/g, "\\'");
        return `<a href="#" class="file-link" onclick="event.preventDefault();window._ccOpenFile('${escaped}')">${match}</a>`;
      });
    },

    renderHTMLPreview(content) {
      if (!content) return '<div class="html-preview"></div>';

      const srcdocContent = content.replace(/&/g, '&amp;').replace(/"/g, '&quot;');

      return '<div class="html-preview">' +
        '<div class="html-preview-tabs">' +
          '<button class="html-tab active" onclick="this.classList.add(\'active\');this.nextElementSibling.classList.remove(\'active\');this.parentElement.nextElementSibling.style.display=\'block\';this.parentElement.nextElementSibling.nextElementSibling.style.display=\'none\'">Preview</button>' +
          '<button class="html-tab" onclick="this.classList.add(\'active\');this.previousElementSibling.classList.remove(\'active\');this.parentElement.nextElementSibling.style.display=\'none\';this.parentElement.nextElementSibling.nextElementSibling.style.display=\'block\'">Source</button>' +
        '</div>' +
        '<iframe class="html-preview-frame" srcdoc="' + srcdocContent + '" sandbox="allow-same-origin"></iframe>' +
        '<div class="html-source" style="display:none">' + this.renderCode(content, 'html') + '</div>' +
        '</div>';
    },
  }));
});
