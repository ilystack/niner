<script lang="ts">
  import { onDestroy, onMount } from 'svelte'
  import { Check, Download, Laptop, Loader2, RefreshCw, Save, Shield, Sliders, Upload, User, Zap } from 'lucide-svelte'
  import Card from '../../lib/ui/Card.svelte'
  import Toggle from '../../lib/ui/Toggle.svelte'
  import Modal from '../../lib/ui/Modal.svelte'
  import Button from '../../lib/ui/Button.svelte'
  import Input from '../../lib/ui/Input.svelte'
  import { api, getAuthHeaders, responseErrorMessage, type DatabaseStats, type Settings } from '../../api/client'
  import { isCompactUnitsEnabled, isProviderTogglePersistent, setCompactUnits, setProviderTogglePersistent } from '../../lib/compactNumber'
  import { oidcClientSecretUpdate } from '../../lib/oidcSettings'
  import { isAdvancedSettingsVisible, setAdvancedSettingsVisible, ANIMATION_LEVELS, getAnimationLevel, setAnimationLevel } from '../../lib/displayPrefs'
  import {
    isFavoritesEnabled,
    isIconRailEnabled,
    setFavoritesEnabled,
    setIconRailEnabled,
  } from '../../lib/sidebarPrefs.svelte.ts'
  import { saveUsagePanels, usagePanelsDirty } from '../../lib/usagePanel.svelte.ts'
  import { normalizeNavOrder, orderHiddenNav } from '../../lib/nav'
  import ProfileLayoutEditor from './profile/ProfileLayoutEditor.svelte'
  import RoutingStrategyCard from './profile/RoutingStrategyCard.svelte'
  import SsoCard from './profile/SsoCard.svelte'

  interface Props {
    settings?: Settings
    onRefresh?: () => void
  }

  let {
    settings = {},
    onRefresh
  }: Props = $props()

  // General Settings State
  let requireLogin = $state(false)
  let sessionTimeout = $state('24h')
  let observabilityMode = $state<'full' | 'errors_only' | 'off'>('full')
  let retentionDays = $state<number>(7)
  let maxRequestRecords = $state<number>(5000)
  let usageHistoryRetentionDays = $state<number>(0)
  let dbStats = $state<DatabaseStats | null>(null)
  let dbStatsError = $state<string | null>(null)
  let isPruning = $state(false)
  let isPruningUsage = $state(false)
  let isVacuuming = $state(false)
  let isRestarting = $state(false)
  let appName = $state('')
  let appLogoUrl = $state('')
  let appDescription = $state('')
  let appTagline = $state('')
  let loginLogo = $state('')
  let trayAppName = $state('')
  let trayIcon = $state('')

  // Routing Strategy State
  let fallbackStrategy = $state('failover')
  // Unit abbreviation is a localStorage-only preference (compactUnits key);
  // there is no server-side setting for it.
  // Provider card on/off switch visibility (providerTogglePersistent,
  // localStorage). On = always visible; off = hover reveal on desktop.
  let providerTogglePersistent = $state(isProviderTogglePersistent())
  // Animation level (displayAnimationLevel, localStorage). Applied to <html> so
  // the global rules in index.css can read it without per-component classes.
  let animationLevel = $state(getAnimationLevel())
  let compactUnits = $state(isCompactUnitsEnabled())
  // Usage detail panels (Activity Heatmap, Node Health) start collapsed; the
  // switch below flips that default (detailsExpandedByDefault, localStorage).
  // Pinned sidebar entries (navFavoritesEnabled, localStorage). On by default:
  // the section is empty until something is pinned, so an untouched install
  // gains nothing and loses nothing.
  let favoritesEnabled = $state(isFavoritesEnabled())
  // Collapse to icons (navIconRail, localStorage). Off by default because it
  // hides every label at once, which is a layout to opt into.
  let iconRail = $state(isIconRailEnabled())

  // The heavy blocks below — the currency rate grid, the per-panel Usage list
  // with its arrangement controls, and the sidebar feature-visibility row — stay
  // folded until this is on. A disclosure preference like the two above, not a
  // feature flag: the currency still formats every cost and the arrangement
  // still drives the Usage page while folded.
  let advancedSettings = $state(isAdvancedSettingsVisible())
  // Usage-page panel visibility and arrangement. The card below edits the draft
  // in lib/usagePanel.svelte.ts; the global Save writes it with the rest of the
  // form, so an edit there raises the same bottom-right reminder a switch does.

  let stickyRoundRobinLimit = $state(3)
  let comboStrategy = $state('first-model')
  // 0 means off: the member walk keeps its exhaustive behaviour until an
  // operator asks for a bound.
  let comboMemberAttemptCap = $state(0)
  // Milliseconds; 0 means off, so an upgrade never shortens a generation.
  let totalRequestTimeoutMs = $state(0)
  let forceFallback = $state(false)
  let qoderCheckin = $state(false)
  let minimaxCheckin = $state(false)
  // Codex plan order: off by default, and the tier list is empty until the
  // operator fills it, so an untouched install keeps today's routing.
  let codexPlanOrderEnabled = $state(false)
  let codexPlanOrderTiers = $state<string[]>([])

  // Feature Visibility: ids of the sidebar entries this deployment hides. The
  // entry list itself lives in web/src/lib/nav.ts, shared with the sidebar.
  let hiddenNav = $state<string[]>([])
  // The order those entries are drawn in. Empty means "the order
  // web/src/lib/nav.ts declares", which is what Reset order writes back.
  let navOrder = $state<string[]>([])
  // A visibility change is not saved until the operator presses Save, so the
  // button is offered on its own for a few seconds after a change.
  let showSaveHint = $state(false)
  let saveHintTimer: ReturnType<typeof setTimeout> | null = null
  // Currency & rates: the display currency every cost surface reads. The catalog
  // and the formatting rules live in web/src/lib/currency.ts.
  let currencyCode = $state('USD')
  let currencyRates = $state<Record<string, number>>({})
  let currencyShowBoth = $state(false)
  let currencyUpdatedAt = $state<string | undefined>(undefined)
  let isRefreshingRates = $state(false)
  let ratesMessage = $state<string | null>(null)

  // Password Management State
  let currentPassword = $state('')
  let newPassword = $state('')
  let confirmNewPassword = $state('')
  let isUpdatingPassword = $state(false)
  let passwordSuccessMessage = $state<string | null>(null)
  let passwordErrorMessage = $state<string | null>(null)
  let showPasswordFields = $state(false)
  let showCurrPwd = $state(false)
  let showNewPwd = $state(false)
  let showConfirmPwd = $state(false)

  // SSO State
  let authMode = $state<'password' | 'oidc' | 'saml'>('password')
  let oidcIssuerUrl = $state('')
  let oidcClientId = $state('')
  // The client secret is write-only: GET /api/settings strips it, so it is
  // never loaded into this field (see the loadSettings SSO block, which
  // deliberately has no oidcClientSecret line). A blank field keeps the
  // stored secret; typing a value replaces it.
  let oidcClientSecret = $state('')
  let oidcScopes = $state('openid profile email')
  let oidcLoginLabel = $state('Sign in with OIDC')

  let samlEntryPoint = $state('')
  let samlIssuer = $state('')
  let samlCert = $state('')
  let samlLoginLabel = $state('Sign in with SAML SSO')

  // Save states
  let isSavingSettings = $state(false)
  let saveSuccess = $state(false)

  // Database Backup / Import
  let isDownloadingBackup = $state(false)
  let isImportingBackup = $state(false)
  let fileInput: HTMLInputElement | null = $state(null)
  let dbPassword = $state('')
  let dbAuthOpen = $state(false)
  let pendingImportFile: File | null = $state(null)

  $effect(() => {
    if (settings) {
      requireLogin = !!settings.requireLogin
      if (settings.observabilityMode === 'full' || settings.observabilityMode === 'errors_only' || settings.observabilityMode === 'off') {
        observabilityMode = settings.observabilityMode
      }
      if (typeof settings.retentionDays === 'number') retentionDays = settings.retentionDays
      if (typeof settings.maxRequestRecords === 'number') maxRequestRecords = settings.maxRequestRecords
      if (typeof settings.usageHistoryRetentionDays === 'number') {
        usageHistoryRetentionDays = settings.usageHistoryRetentionDays
      }
      if (typeof settings.sessionTimeout === 'string') sessionTimeout = settings.sessionTimeout
      if (typeof settings.fallbackStrategy === 'string') fallbackStrategy = settings.fallbackStrategy
      if (typeof settings.stickyRoundRobinLimit === 'number') stickyRoundRobinLimit = settings.stickyRoundRobinLimit
      if (typeof settings.comboStrategy === 'string') comboStrategy = settings.comboStrategy
      if (typeof settings.comboMemberAttemptCap === 'number') comboMemberAttemptCap = settings.comboMemberAttemptCap
      if (typeof settings.totalRequestTimeoutMs === 'number') totalRequestTimeoutMs = settings.totalRequestTimeoutMs
      if (typeof settings.forceFallback === 'boolean') forceFallback = settings.forceFallback
      if (typeof settings.qoderCheckin === 'boolean') qoderCheckin = settings.qoderCheckin
      if (typeof settings.minimaxCheckin === 'boolean') minimaxCheckin = settings.minimaxCheckin
      if (typeof settings.codexPlanOrderEnabled === 'boolean') {
        codexPlanOrderEnabled = settings.codexPlanOrderEnabled
      }
      if (Array.isArray(settings.codexPlanOrderTiers)) {
        codexPlanOrderTiers = settings.codexPlanOrderTiers.filter((t) => typeof t === 'string')
      }

      // SSO
      if (settings.authMode === 'oidc' || settings.authMode === 'saml') authMode = settings.authMode
      if (typeof settings.oidcIssuerUrl === 'string') oidcIssuerUrl = settings.oidcIssuerUrl
      if (typeof settings.oidcClientId === 'string') oidcClientId = settings.oidcClientId
      if (typeof settings.oidcScopes === 'string') oidcScopes = settings.oidcScopes
      if (typeof settings.oidcLoginLabel === 'string') oidcLoginLabel = settings.oidcLoginLabel

      if (typeof settings.samlEntryPoint === 'string') samlEntryPoint = settings.samlEntryPoint
      if (typeof settings.samlIssuer === 'string') samlIssuer = settings.samlIssuer
      if (typeof settings.samlCert === 'string') samlCert = settings.samlCert
      if (typeof settings.samlLoginLabel === 'string') samlLoginLabel = settings.samlLoginLabel

      // Feature Visibility
      hiddenNav = orderHiddenNav(settings.navVisibility)
      navOrder = normalizeNavOrder(settings.navVisibility)

      // Whitelabel branding
      if (typeof settings.appName === 'string') appName = settings.appName
      if (typeof settings.appLogoUrl === 'string') appLogoUrl = settings.appLogoUrl
      if (typeof settings.appDescription === 'string') appDescription = settings.appDescription
      if (typeof settings.appTagline === 'string') appTagline = settings.appTagline
      if (typeof settings.loginLogo === 'string') loginLogo = settings.loginLogo
      if (typeof settings.trayAppName === 'string') trayAppName = settings.trayAppName
      if (typeof settings.trayIcon === 'string') trayIcon = settings.trayIcon

      // Currency
      applyCurrency(settings.displayCurrency)
      if (savedSettingsSnapshot === null) {
        savedSettingsSnapshot = settingsSnapshot()
      }
    }
  })

  async function loadSettings() {
    try {
      const s = await api.getSettings()
      if (s) {
        requireLogin = !!s.requireLogin
        if (s.sessionTimeout) sessionTimeout = String(s.sessionTimeout)
        if (s.fallbackStrategy) fallbackStrategy = String(s.fallbackStrategy)
        if (typeof s.stickyRoundRobinLimit === 'number') stickyRoundRobinLimit = s.stickyRoundRobinLimit
        // Feature Visibility
        hiddenNav = orderHiddenNav(s.navVisibility)
        navOrder = normalizeNavOrder(s.navVisibility)
        if (s.comboStrategy) comboStrategy = String(s.comboStrategy)
        if (typeof s.comboMemberAttemptCap === 'number') comboMemberAttemptCap = s.comboMemberAttemptCap
        if (typeof s.totalRequestTimeoutMs === 'number') totalRequestTimeoutMs = s.totalRequestTimeoutMs
        if (typeof s.forceFallback === 'boolean') forceFallback = s.forceFallback
        if (typeof s.codexPlanOrderEnabled === 'boolean') {
          codexPlanOrderEnabled = s.codexPlanOrderEnabled
        }
        if (Array.isArray(s.codexPlanOrderTiers)) {
          codexPlanOrderTiers = s.codexPlanOrderTiers.filter((t) => typeof t === 'string')
        }
        if (typeof s.appName === 'string') appName = s.appName
        if (typeof s.appLogoUrl === 'string') appLogoUrl = s.appLogoUrl
        if (typeof s.appDescription === 'string') appDescription = s.appDescription
        if (typeof s.appTagline === 'string') appTagline = s.appTagline
        if (typeof s.loginLogo === 'string') loginLogo = s.loginLogo
        if (typeof s.trayAppName === 'string') trayAppName = s.trayAppName
        if (typeof s.trayIcon === 'string') trayIcon = s.trayIcon

        if (s.authMode === 'oidc' || s.authMode === 'saml') authMode = s.authMode
        if (s.oidcIssuerUrl) oidcIssuerUrl = String(s.oidcIssuerUrl)
        if (s.oidcClientId) oidcClientId = String(s.oidcClientId)
        if (s.oidcScopes) oidcScopes = String(s.oidcScopes)
        if (s.oidcLoginLabel) oidcLoginLabel = String(s.oidcLoginLabel)

        if (s.samlEntryPoint) samlEntryPoint = String(s.samlEntryPoint)
        if (s.samlIssuer) samlIssuer = String(s.samlIssuer)
        if (s.samlCert) samlCert = String(s.samlCert)
        if (s.samlLoginLabel) samlLoginLabel = String(s.samlLoginLabel)
        applyCurrency(s.displayCurrency)
        savedSettingsSnapshot = settingsSnapshot()
      }
    } catch {
      // silent
    }
  }

  let savedSettingsSnapshot = $state<string | null>(null)

  function settingsSnapshot(): string {
    return JSON.stringify({
      requireLogin,
      sessionTimeout,
      fallbackStrategy,
      stickyRoundRobinLimit,
      comboStrategy,
      comboMemberAttemptCap,
      totalRequestTimeoutMs,
      forceFallback,
      authMode,
      oidcIssuerUrl,
      oidcClientId,
      oidcClientSecret,
      oidcScopes,
      oidcLoginLabel,
      samlEntryPoint,
      samlIssuer,
      samlCert,
      samlLoginLabel,
      hiddenNav,
      navOrder,
    })
  }

  let isSettingsDirty = $derived(
    savedSettingsSnapshot !== null &&
      (settingsSnapshot() !== savedSettingsSnapshot || usagePanelsDirty())
  )

  onMount(() => {
    loadSettings()
    // The storage card below renders its numbers and its actions from dbStats, so
    // it stays empty (and the ledger row count and prune button stay hidden)
    // until something asks for them. Without this the operator has to press a
    // button that is not on the page yet in order to see the page.
    loadDbStats()
  })

  /** Offers the save button for a few seconds after a visibility change. */
  function markUnsaved() {
    showSaveHint = true
    if (saveHintTimer) clearTimeout(saveHintTimer)
    saveHintTimer = setTimeout(() => (showSaveHint = false), 4000)
  }

  onDestroy(() => {
    if (saveHintTimer) clearTimeout(saveHintTimer)
  })

  /**
   * Any edit in the settings form raises the save reminder. Controls that save
   * themselves opt out with data-save-hint="off": the Display card, whose
   * preferences live in localStorage, the password form, the backup file
   * picker, and the backup password dialog.
   *
   * The switches are <button role="switch">, so they emit click rather than
   * input/change; every other button in the form either saves on its own or
   * opens a dialog, so only a switch click counts.
   */
  function handleSettingsInput(event: Event) {
    const target = event.target as HTMLElement | null
    if (target?.closest('[data-save-hint="off"]')) return
    if (event.type === 'click' && !target?.closest('button[role="switch"]')) return
    markUnsaved()
  }

  /** Pushes the stored currency setting into the panel's fields and the store. */
  function applyCurrency(value: unknown) {
    const normalized = normalizeDisplayCurrency(value)
    currencyCode = normalized.code
    currencyRates = { ...normalized.rates }
    currencyShowBoth = normalized.showBoth
    currencyUpdatedAt = normalized.updatedAt
    setDisplayCurrency(normalized)
  }

  /** The object this panel saves, and the one the cost surfaces read. */
  function currencySetting(): DisplayCurrency {
    return {
      code: currencyCode,
      rates: currencyRates,
      showBoth: currencyShowBoth,
      ...(currencyUpdatedAt ? { updatedAt: currencyUpdatedAt } : {}),
    }
  }

  /** An emptied field drops the rate, so the seed shows through again. */
  function setRate(code: string, raw: string) {
    if (raw === '') {
      const next = { ...currencyRates }
      delete next[code]
      currencyRates = next
      return
    }
    const value = Number(raw)
    if (!Number.isFinite(value) || value <= 0) return
    currencyRates = { ...currencyRates, [code]: value }
  }

  /**
   * Asks the server for the live rates the catalog cares about. A failure leaves
   * the manual table untouched — it is a refresh, never a clear.
   */
  async function refreshRates() {
    isRefreshingRates = true
    ratesMessage = null
    try {
      const result = await api.refreshCurrencyRates({
        code: currencyCode,
        showBoth: currencyShowBoth,
        codes: CURRENCY_CATALOG.map((option) => option.code),
      })
      applyCurrency(result.displayCurrency)
      // The server overlays the provider's rates on the manual table, so a code
      // it did not publish kept its rate; say so instead of letting the count
      // read as if those rates had been dropped.
      ratesMessage = describeRefreshRates(
        result.ratesStored,
        result.ratesMissing,
        new URL(result.source).host
      )
      onRefresh?.()
    } catch (err) {
      ratesMessage = `Refresh failed, the rates below are unchanged: ${
        err instanceof Error ? err.message : String(err)
      }`
    } finally {
      isRefreshingRates = false
    }
  }

  async function handleSaveAll() {
    isSavingSettings = true
    saveSuccess = false
    try {
      await api.updateSettings({
        requireLogin,
        sessionTimeout,
        enableObservability: observabilityMode !== 'off',
        observabilityMode,
        retentionDays,
        maxRequestRecords,
        fallbackStrategy,
        usageHistoryRetentionDays,
        stickyRoundRobinLimit,
        comboStrategy,
        comboMemberAttemptCap,
        totalRequestTimeoutMs,
        forceFallback,
        qoderCheckin,
        minimaxCheckin,
        codexPlanOrderEnabled,
        codexPlanOrderTiers,
        appName: appName.trim(),
        appLogoUrl: appLogoUrl.trim(),
        appDescription: appDescription.trim(),
        appTagline: appTagline.trim(),
        loginLogo: loginLogo.trim(),
        trayAppName: trayAppName.trim(),
        trayIcon: trayIcon.trim(),
        authMode,
        oidcIssuerUrl,
        oidcClientId,
        ...oidcClientSecretUpdate(oidcClientSecret),
        oidcScopes,
        oidcLoginLabel,
        navVisibility: { hidden: hiddenNav, order: navOrder },
        samlEntryPoint,
        samlIssuer,
        samlCert,
        samlLoginLabel,
        displayCurrency: currencySetting(),
      })
      // The arrangement is a localStorage preference, so it is written only once
      // the settings it was edited alongside have been kept.
      if (usagePanelsDirty()) saveUsagePanels()
      saveSuccess = true
      // The secret was just stored server-side; clear it from the form so a
      // later save does not resend it (and it never sits in the page state).
      oidcClientSecret = ''
      savedSettingsSnapshot = settingsSnapshot()
      showSaveHint = false
      if (saveHintTimer) clearTimeout(saveHintTimer)
      saveHintTimer = null
      onRefresh?.()
      setTimeout(() => (saveSuccess = false), 3000)
    } catch (err) {
      alert(`Failed to save settings: ${err instanceof Error ? err.message : String(err)}`)
    } finally {
      isSavingSettings = false
    }
  }

  async function handleUpdatePassword(e: SubmitEvent) {
    e.preventDefault()
    passwordErrorMessage = null
    passwordSuccessMessage = null

    if (newPassword !== confirmNewPassword) {
      passwordErrorMessage = 'Passwords do not match'
      return
    }
    if (newPassword.length < 6) {
      passwordErrorMessage = 'Password must be at least 6 characters'
      return
    }

    isUpdatingPassword = true
    try {
      await api.updateSettings({
        currentPassword,
        newPassword,
      })
      passwordSuccessMessage = 'Password updated successfully!'
      currentPassword = ''
      newPassword = ''
      confirmNewPassword = ''
      showPasswordFields = false
      onRefresh?.()
    } catch (err) {
      passwordErrorMessage = err instanceof Error ? err.message : 'Failed to update password'
    } finally {
      isUpdatingPassword = false
    }
  }

  // closeDbAuth is the single dismissal path for the password modal. Modal
  // wires Escape, the overlay and both ✕ buttons to onClose, and an import
  // already in flight is a destructive operation the user must not be able to
  // abandon by pressing a key — dismissing the dialog would leave the POST
  // running and then wipe the database on completion.
  function closeDbAuth() {
    if (isImportingBackup || isDownloadingBackup) return
    dbAuthOpen = false
    dbPassword = ''
    pendingImportFile = null
  }

  function handleDownloadBackup() {
    if (isImportingBackup || isDownloadingBackup) return
    dbPassword = ''
    pendingImportFile = null
    dbAuthOpen = true
  }

  async function runDownloadBackup() {
    isDownloadingBackup = true
    const password = dbPassword
    try {
      const res = await fetch('/api/settings/database', {
        headers: { ...getAuthHeaders(), 'x-9r-password': password },
      })
      if (!res.ok) {
        throw new Error(await responseErrorMessage(res, 'Failed to export database'))
      }
      const blob = await res.blob()
      const url = URL.createObjectURL(blob)
      const a = document.createElement('a')
      const stamp = new Date().toISOString().replace(/[.:]/g, '-')
      a.href = url
      a.download = `niner-backup-${stamp}.json`
      document.body.appendChild(a)
      a.click()
      setTimeout(() => {
        document.body.removeChild(a)
        URL.revokeObjectURL(url)
      }, 1000)
    } catch (err) {
      alert(`Failed to download backup: ${err instanceof Error ? err.message : String(err)}`)
    } finally {
      isDownloadingBackup = false
      dbAuthOpen = false
      dbPassword = ''
    }
  }

  function handleFileSelected(e: Event) {
    if (isImportingBackup || isDownloadingBackup) return
    const target = e.target as HTMLInputElement
    const file = target.files?.[0]
    if (!file) return

    target.value = ''
    pendingImportFile = file
    dbPassword = ''
    dbAuthOpen = true
  }

  async function runImportBackup() {
    const file = pendingImportFile
    if (!file) return
    // Snapshot the password before the first await: file.text() and
    // JSON.parse() can both yield, and reading live state afterwards would let a
    // concurrent dismissal blank the credential the request is authorized with.
    const password = dbPassword
    isImportingBackup = true
    try {
      let res: Response
      const isZip = file.name.endsWith('.zip') || file.type === 'application/zip'
      if (isZip) {
        const buffer = await file.arrayBuffer()
        res = await fetch('/api/settings/database', {
          method: 'POST',
          headers: { ...getAuthHeaders(), 'x-9r-password': password, 'Content-Type': 'application/zip' },
          body: buffer,
        })
      } else {
        const raw = await file.text()
        const payload = JSON.parse(raw)
        res = await fetch('/api/settings/database', {
          method: 'POST',
          headers: { ...getAuthHeaders(), 'x-9r-password': password, 'Content-Type': 'application/json' },
          body: JSON.stringify(payload),
        })
      }
      if (!res.ok) {
        throw new Error(await responseErrorMessage(res, 'Failed to import database'))
      }
      alert('Database backup imported successfully! Reloading page...')
      window.location.reload()
    } catch (err) {
      alert(`Failed to import database: ${err instanceof Error ? err.message : String(err)}`)
    } finally {
      isImportingBackup = false
      pendingImportFile = null
      dbAuthOpen = false
      dbPassword = ''
    }
  }

  async function loadDbStats() {
    try {
      dbStats = await api.getDatabaseStats()
      dbStatsError = null
    } catch (err) {
      // The card renders without the numbers rather than not at all: the rows
      // fall back to "—" and the prune/vacuum actions stay reachable, because a
      // failed probe must not take the buttons with it.
      dbStatsError = err instanceof Error ? err.message : String(err)
    }
  }

  async function handlePrune() {
    if (!confirm('Prune expired request details according to retention settings?')) return
    try {
      isPruning = true
      const res = await api.pruneDatabase()
      alert(`Pruned ${res.pruned} record(s).`)
      await loadDbStats()
    } catch (err) {
      alert(`Failed to prune: ${err instanceof Error ? err.message : String(err)}`)
    } finally {
      isPruning = false
    }
  }


  async function handlePruneUsage() {
    const daysLabel = usageHistoryRetentionDays > 0 ? `${usageHistoryRetentionDays} days` : '30 days'
    const effectiveDays = usageHistoryRetentionDays > 0 ? usageHistoryRetentionDays : 30
    try {
      isPruningUsage = true
      const preview = await api.pruneUsageHistory({ days: effectiveDays, dryRun: true })
      const oldest = dbStats?.usageHistoryOldestTimestamp ? ` (oldest row: ${dbStats.usageHistoryOldestTimestamp.slice(0, 10)})` : ''
      const prompt = `Prune usage history older than ${daysLabel}${oldest}?\n\nThis will permanently delete ${preview.wouldDelete?.toLocaleString() ?? 0} request records before ${preview.cutoff.slice(0, 10)}. Per-key token budgets will be carried over.\n\nType "PRUNE" to confirm:`
      const answer = window.prompt(prompt)
      if (answer !== 'PRUNE') return

      const res = await api.pruneUsageHistory({ days: effectiveDays })
      alert(`Pruned ${res.pruned?.toLocaleString() ?? 0} ledger record(s). ${res.carriedTokens?.toLocaleString() ?? 0} tokens carried into per-key budgets.`)
      await loadDbStats()
    } catch (err) {
      alert(`Failed to prune usage history: ${err instanceof Error ? err.message : String(err)}`)
    } finally {
      isPruningUsage = false
    }
  }
  async function handleVacuum() {
    if (!confirm('Compact SQLite database (VACUUM)? This will return unallocated pages back to disk.')) return
    try {
      isVacuuming = true
      await api.vacuumDatabase()
      alert('Database vacuumed successfully!')
      await loadDbStats()
    } catch (err) {
      alert(`Failed to vacuum: ${err instanceof Error ? err.message : String(err)}`)
    } finally {
      isVacuuming = false
    }
  }

  async function handleRestartGateway() {
    if (!confirm('Restart the gateway process? Every in-flight request is dropped.')) return
    const answer = window.prompt('Type "RESTART" to confirm:')
    if (answer !== 'RESTART') return
    isRestarting = true
    try {
      await api.restartGateway()
    } catch (err) {
      isRestarting = false
      alert(`Failed to restart: ${err instanceof Error ? err.message : String(err)}`)
      return
    }
    // The listener closes, then a replacement process takes the port. Give the
    // drain a moment, then poll an authenticated endpoint: a 200 means the new
    // process is serving, so reload instead of leaving a dead page.
    await new Promise((resolve) => setTimeout(resolve, 2000))
    for (let attempt = 0; attempt < 30; attempt++) {
      try {
        await api.getDatabaseStats()
        window.location.reload()
        return
      } catch {
        await new Promise((resolve) => setTimeout(resolve, 1000))
      }
    }
    isRestarting = false
    alert('The gateway did not answer after a restart. Check the process log.')
  }

  function formatBytes(bytes?: number): string {
    if (!bytes || bytes <= 0) return '0 B'
    const units = ['B', 'KB', 'MB', 'GB']
    const i = Math.floor(Math.log(bytes) / Math.log(1024))
    return `${(bytes / Math.pow(1024, i)).toFixed(i > 0 ? 1 : 0)} ${units[i]}`
  }
</script>

<div class="flex flex-col gap-6">
  <!-- PAGE HEADER & SAVE BUTTON -->
  <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-4">
    <div class="space-y-1">
      <div class="flex items-center gap-2">
        <div class="p-2 rounded-lg bg-brand-500/10 text-brand-500">
          <User class="w-5 h-5" />
        </div>
        <div>
          <h1 class="font-headline text-2xl sm:text-3xl font-bold text-text-main tracking-tight flex items-center gap-2">
            Settings & Profile
          </h1>
          <p class="font-body text-xs sm:text-sm text-text-muted">
            System configuration, authentication credentials, and local data storage
          </p>
        </div>
      </div>
    </div>

    <button
      type="button"
      onclick={handleSaveAll}
      disabled={isSavingSettings || !isSettingsDirty}
      class="flex items-center gap-1.5 px-4 py-2 rounded-lg bg-brand-500 hover:bg-brand-600 disabled:opacity-50 disabled:cursor-not-allowed text-white font-semibold text-xs transition cursor-pointer"
    >
      {#if isSavingSettings}
        <Loader2 class="w-3.5 h-3.5 animate-spin" />
        <span>Saving...</span>
      {:else if saveSuccess}
        <Check class="w-3.5 h-3.5" />
        <span>Settings Saved!</span>
      {:else}
        <Save class="w-3.5 h-3.5" />
        <span>Save Changes</span>
      {/if}
    </button>
  </div>

  <div
    class="grid grid-cols-1 lg:grid-cols-2 gap-5"
    oninput={handleSettingsInput}
    onchange={handleSettingsInput}
    onclick={handleSettingsInput}
  >

    <!-- SECTION 1: Runtime Storage -->
    <Card padding="md" class="space-y-4">
      <div class="flex items-center justify-between pb-2 border-b border-border">
        <div class="flex items-center gap-2">
          <Laptop class="w-4 h-4 text-brand-500" />
          <h2 class="text-sm font-bold text-text-main">Runtime Storage</h2>
        </div>
        <span class="text-[10px] font-mono font-bold px-2 py-0.5 rounded bg-success/10 text-success border border-success/20">
          Server managed
        </span>
      </div>

      <div class="space-y-2 text-xs">
        <div class="p-3 rounded-xl bg-bg border border-border space-y-1">
          <div class="text-[10px] text-text-subtle uppercase font-mono tracking-wider font-semibold">
            Default Database Location
          </div>
          <div class="font-mono text-xs text-text-main font-semibold">
            ~/.niner/db/data.sqlite
          </div>
          <div class="text-[11px] text-text-muted pt-1">
            The Go server opens the configured SQLite database in WAL mode. DB_PATH or DATA_DIR may select a different location.
          </div>
          <div class="text-[11px] text-text-subtle pt-1">
            The native server does not run upstream's versioned schema migration. A new empty database must be initialized with a compatible upstream schema before use.
          </div>
          <div class="text-[11px] text-text-subtle pt-1">
            Backups are dashboard-data payloads, not a byte-for-byte copy of the live SQLite file.
          </div>
        </div>

        <div class="flex items-center gap-2 pt-1">
          <button
            type="button"
            onclick={handleDownloadBackup}
            disabled={isDownloadingBackup || isImportingBackup}
            class="flex-1 py-2 px-3 rounded-lg bg-surface-2 hover:bg-surface-3 border border-border text-xs font-semibold text-text-main transition cursor-pointer flex items-center justify-center gap-1.5"
          >
            <Download class="w-3.5 h-3.5 text-brand-500" />
            <span>Download Backup</span>
          </button>

          <input
            type="file"
            data-save-hint="off"
            accept=".zip,.json,application/zip,application/json"
            bind:this={fileInput}
            onchange={handleFileSelected}
            class="hidden"
          />

          <button
            type="button"
            onclick={() => fileInput?.click()}
            disabled={isImportingBackup || isDownloadingBackup}
            class="flex-1 py-2 px-3 rounded-lg bg-surface-2 hover:bg-surface-3 border border-border text-xs font-semibold text-text-main transition cursor-pointer flex items-center justify-center gap-1.5"
          >
            <Upload class="w-3.5 h-3.5 text-text-muted" />
            <span>Import Backup</span>
          </button>
        </div>
      </div>
    </Card>

    <!-- SECTION 2: Security & Master Password -->
    <Card padding="md" class="space-y-4">
      <div class="flex items-center justify-between pb-2 border-b border-border">
        <div class="flex items-center gap-2">
          <Shield class="w-4 h-4 text-brand-500" />
          <h2 class="text-sm font-bold text-text-main">Security & Password</h2>
        </div>
      </div>

      <div class="space-y-3 text-xs">
        <div class="flex items-start justify-between gap-3">
          <div class="min-w-0">
            <p class="font-semibold text-text-main">Require a password</p>
            <p class="text-[11px] text-text-subtle">
              Off means the dashboard opens without a login for anyone who can reach
              this port — a deliberate choice for a box behind a firewall, never for an
              exposed one. Unset password falls back to
              <code class="font-mono text-brand-500">123456</code>.
            </p>
          </div>
          <Toggle
            checked={requireLogin}
            size="sm"
            label="Require a password for the dashboard"
            onChange={(val) => (requireLogin = val)}
          />
        </div>

        <div class="space-y-1 pt-1">
          <label for="session-timeout" class="block font-semibold text-text-main">Session Timeout</label>
          <select
            id="session-timeout"
            bind:value={sessionTimeout}
            class="w-full px-3 py-2 rounded-lg bg-bg border border-border text-xs text-text-main focus:outline-none focus:border-brand-500"
          >
            <option value="15m">15 Minutes</option>
            <option value="1h">1 Hour</option>
            <option value="24h">24 Hours</option>
            <option value="7d">7 Days</option>
            <option value="never">Never (Stay signed in)</option>
          </select>
        </div>

        <!-- Update Password Toggle & Form -->
        <div class="pt-2 border-t border-border/60">
          <button
            type="button"
            onclick={() => (showPasswordFields = !showPasswordFields)}
            class="text-xs font-semibold text-brand-500 hover:opacity-80 cursor-pointer"
          >
            {showPasswordFields ? 'Hide Change Password' : 'Change Master Password'}
          </button>

          {#if showPasswordFields}
            <form onsubmit={handleUpdatePassword} class="space-y-2.5 pt-3" data-save-hint="off">
              {#if passwordErrorMessage}
                <div class="p-2.5 rounded-lg bg-danger/10 border border-danger/20 text-red-600 dark:text-red-400 text-[11px]">
                  {passwordErrorMessage}
                </div>
              {/if}
              {#if passwordSuccessMessage}
                <div class="p-2.5 rounded-lg bg-success/10 border border-success/20 text-success text-[11px]">
                  {passwordSuccessMessage}
                </div>
              {/if}

              <div class="space-y-1">
                <label for="curr-pwd" class="block text-[11px] font-semibold text-text-muted">Current Password</label>
                <div class="relative">
                <input
                  id="curr-pwd"
                  type={showCurrPwd ? "text" : "password"}

                  bind:value={currentPassword}
                  placeholder="123456"
                  class="w-full px-3 py-1.5 rounded-lg bg-bg border border-border text-xs font-mono text-text-main focus:outline-none focus:border-brand-500"
                  required
                />
                <button
                  type="button"
                  onclick={() => (showCurrPwd = !showCurrPwd)}
                  class="absolute inset-y-0 right-0 flex items-center pr-3 text-text-muted hover:text-text-main transition-colors cursor-pointer"
                  aria-label={showCurrPwd ? "Hide password" : "Show password"}
                >
                  <span class="material-symbols-outlined text-[18px]">
                    {showCurrPwd ? "visibility_off" : "visibility"}
                  </span>
                </button>
              </div>
              </div>

              <div class="space-y-1">
                <label for="new-pwd" class="block text-[11px] font-semibold text-text-muted">New Password</label>
                <div class="relative">
                <input
                  id="new-pwd"
                  type={showNewPwd ? "text" : "password"}

                  bind:value={newPassword}
                  placeholder="At least 6 characters"
                  class="w-full px-3 py-1.5 rounded-lg bg-bg border border-border text-xs font-mono text-text-main focus:outline-none focus:border-brand-500"
                  required
                />
                <button
                  type="button"
                  onclick={() => (showNewPwd = !showNewPwd)}
                  class="absolute inset-y-0 right-0 flex items-center pr-3 text-text-muted hover:text-text-main transition-colors cursor-pointer"
                  aria-label={showNewPwd ? "Hide password" : "Show password"}
                >
                  <span class="material-symbols-outlined text-[18px]">
                    {showNewPwd ? "visibility_off" : "visibility"}
                  </span>
                </button>
              </div>
              </div>

              <div class="space-y-1">
                <label for="confirm-pwd" class="block text-[11px] font-semibold text-text-muted">Confirm New Password</label>
                <div class="relative">
                <input
                  id="confirm-pwd"
                  type={showConfirmPwd ? "text" : "password"}

                  bind:value={confirmNewPassword}
                  placeholder="Re-enter new password"
                  class="w-full px-3 py-1.5 rounded-lg bg-bg border border-border text-xs font-mono text-text-main focus:outline-none focus:border-brand-500"
                  required
                />
                <button
                  type="button"
                  onclick={() => (showConfirmPwd = !showConfirmPwd)}
                  class="absolute inset-y-0 right-0 flex items-center pr-3 text-text-muted hover:text-text-main transition-colors cursor-pointer"
                  aria-label={showConfirmPwd ? "Hide password" : "Show password"}
                >
                  <span class="material-symbols-outlined text-[18px]">
                    {showConfirmPwd ? "visibility_off" : "visibility"}
                  </span>
                </button>
              </div>
              </div>

              <button
                type="submit"
                disabled={isUpdatingPassword || !currentPassword || !newPassword || !confirmNewPassword}
                class="w-full py-2 px-3 rounded-lg bg-brand-500 hover:bg-brand-600 disabled:opacity-50 disabled:cursor-not-allowed text-white font-semibold text-xs transition cursor-pointer"
              >
                {isUpdatingPassword ? 'Updating...' : 'Update Password'}
              </button>
            </form>
          {/if}
        </div>
      </div>
    </Card>
    <SsoCard
      bind:authMode
      bind:oidcIssuerUrl
      bind:oidcClientId
      bind:oidcClientSecret
      bind:oidcScopes
      bind:samlEntryPoint
      bind:samlIssuer
      bind:samlCert
    />
    <RoutingStrategyCard
      bind:fallbackStrategy
      bind:stickyRoundRobinLimit
      bind:comboStrategy
      bind:comboMemberAttemptCap
      bind:totalRequestTimeoutMs
      bind:forceFallback
    />

    <!-- Gateway process -->
    <Card id="gateway-process" padding="md" class="space-y-3">
      <div class="flex items-center gap-2 pb-2 border-b border-border">
        <RefreshCw class="w-4 h-4 text-brand-500" />
        <h2 class="text-sm font-bold text-text-main">Gateway Process</h2>
      </div>
      <p class="text-xs text-text-muted leading-relaxed">
        Restart the gateway binary in place. In-flight requests are dropped and the dashboard reconnects once the
        replacement is listening. Docker containers exit and come back only when their restart policy allows it.
      </p>
      <button
        type="button"
        onclick={handleRestartGateway}
        disabled={isRestarting}
        class="flex items-center gap-1.5 px-3 py-1.5 rounded-lg bg-brand-500/10 hover:bg-brand-500/20 border border-brand-500/30 text-xs text-brand-500 font-semibold transition cursor-pointer disabled:opacity-50"
      >
        <RefreshCw class="w-3.5 h-3.5 {isRestarting ? 'animate-spin' : ''}" />
        <span>{isRestarting ? 'Restarting...' : 'Restart Gateway'}</span>
      </button>
    </Card>

    <!-- Save reminder: an operator who flipped a switch must not walk away
         without saving. It appears on a change and hides itself again after a
         few seconds (markUnsaved). -->
    {#if showSaveHint}
      <div
        role="status"
        class="fixed bottom-5 right-5 z-40 flex items-center gap-3 rounded-[10px] border border-border bg-surface-2 px-4 py-3 shadow-[var(--shadow-elev)]"
      >
        <span class="text-xs text-text-muted">Unsaved changes</span>
        <Button variant="primary" onclick={handleSaveAll} loading={isSavingSettings} disabled={!isSettingsDirty}>
          <Save class="w-3.5 h-3.5" />
          <span>Save</span>
        </Button>
      </div>
    {/if}

    <Modal
      isOpen={dbAuthOpen}
      onClose={closeDbAuth}
      title={pendingImportFile ? 'Confirm Import' : 'Confirm Download'}
      size="sm"
    >
      <div class="space-y-3" data-save-hint="off">
        <p class="text-text-muted">
          {pendingImportFile
            ? `Import "${pendingImportFile.name}"? This will overwrite existing server data.`
            : 'Download a full backup of the dashboard database (.json file)?'}
        </p>
        <Input
          type="password"
          label="Dashboard password"
          placeholder="Enter password to authorize"
          bind:value={dbPassword}
        />
      </div>
      {#snippet footer()}
        <Button variant="ghost" onclick={closeDbAuth} disabled={isImportingBackup || isDownloadingBackup}>
          Cancel
        </Button>
        <Button
          variant="primary"
          onclick={() => (pendingImportFile ? runImportBackup() : runDownloadBackup())}
          loading={isImportingBackup || isDownloadingBackup}
        >
          {pendingImportFile ? 'Import' : 'Download'}
        </Button>
      {/snippet}
    </Modal>
  </div>
</div>
