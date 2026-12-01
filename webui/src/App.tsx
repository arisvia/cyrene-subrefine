import { type Component, type JSX, Show, onMount, createEffect, lazy, Suspense } from 'solid-js'
import { HashRouter, Route, A, useLocation } from '@solidjs/router'
import { useAuthStore } from './stores/auth'
import { useSubscriptionsStore } from './stores/subscriptions'
import { useKeysStore } from './stores/keys'
import { useTemplatesStore } from './stores/templates'
import { ThemeToggle, LanguageToggle } from './components/layout/Sidebar'
import { useI18n } from './i18n'
import {
  AppShell, type AppShellNavItem, Toaster, ModalHost, Skeleton, IconButton, BackToTop, Badge, toast,
  IconHome, IconLayers, IconKey, IconSettings, IconLogout, IconZap,
} from 'cyrene-ui'
import { SubrefineLogo } from './components/ui/SubrefineLogo'
import { LoginModal } from './components/layout/LoginModal'
import Home from './pages/Home'
const Subscriptions = lazy(() => import('./pages/Subscriptions'))
const Keys = lazy(() => import('./pages/Keys'))
const Settings = lazy(() => import('./pages/Settings'))

const App: Component = () => {
  const auth = useAuthStore()
  const subs = useSubscriptionsStore()
  const keysPool = useKeysStore()
  const templates = useTemplatesStore()
  const { t } = useI18n()

  onMount(() => {
    void auth.probe().then(() => {
      if (auth.authenticated()) void subs.load()
    })
  })

  // Reload the list whenever the session becomes valid (login, cookie re-entry).
  createEffect(() => {
    if (auth.authenticated()) {
      void subs.load(true)
      void keysPool.load()
      void templates.load()
    }
  })

  // The static index.html ships the zh title; keep the browser tab honest
  // when the operator switches to English.
  createEffect(() => {
    document.title = t('common.docTitle')
  })

  // Layout is passed as the Router root so the sidebar <A> links stay inside router context.
  const Layout: Component<{ children?: JSX.Element }> = props => {
    const location = useLocation()
    const pageTitle = () => {
      const titles = {
        subscriptions: 'nav.subscriptions',
        keys: 'nav.keys',
        settings: 'nav.settings',
      } as const
      const route = location.pathname.split('/')[1] as keyof typeof titles
      return t(titles[route] ?? 'nav.overview')
    }

    createEffect(() => {
      location.pathname
      window.scrollTo(0, 0)
    })

    const navItems = (): AppShellNavItem[] => [
      {
        id: '/', label: t('nav.overview'), icon: <IconHome class="w-4 h-4 shrink-0" />,
        href: '/', group: t('nav.groupMain'), active: location.pathname === '/',
      },
      {
        id: '/subscriptions', label: t('nav.subscriptions'), icon: <IconLayers class="w-4 h-4 shrink-0" />,
        href: '/subscriptions', group: t('nav.groupMain'),
        active: location.pathname === '/subscriptions' || location.pathname.startsWith('/subscriptions/'),
      },
      {
        id: '/keys', label: t('nav.keys'), icon: <IconKey class="w-4 h-4 shrink-0" />,
        href: '/keys', group: t('nav.groupMain'),
        active: location.pathname === '/keys' || location.pathname.startsWith('/keys/'),
      },
      {
        id: '/settings', label: t('nav.settings'), icon: <IconSettings class="w-4 h-4 shrink-0" />,
        href: '/settings', group: t('nav.groupSystem'),
        active: location.pathname === '/settings' || location.pathname.startsWith('/settings/'),
      },
    ]

    const Brand = () => (
      <div class="flex items-center gap-3 min-w-0">
        <SubrefineLogo class="w-8 h-8 shrink-0" />
        <div class="min-w-0">
          <div class="text-sm font-bold leading-tight truncate text-foreground">Cyrene Subrefine</div>
          <div class="text-3xs leading-tight text-faint truncate">{t('nav.tagline')}</div>
        </div>
      </div>
    )

    const TopBar = () => (
      <>
        <div class="mr-auto flex items-center gap-2 text-xs text-muted min-w-0">
          <span class="truncate font-medium">{pageTitle()}</span>
          <span class="text-faint hidden lg:inline" aria-hidden="true">/</span>
          <span class="text-faint hidden lg:inline">{t('nav.tagline')}</span>
        </div>
        <Show when={auth.authenticated()}>
          <Badge tone="green">{t('overview.subsEnabled')}: {subs.totals().enabled}</Badge>
          <span class="hidden sm:flex items-center gap-1.5 text-xs text-faint font-mono">
            <IconZap size={12} class="text-accent" />
            {subs.totals().subs}
          </span>
          <IconButton
            onClick={() => {
              auth.logout()
              toast.success(t('login.loggedOut'))
            }}
            title={t('login.logout')}
            aria-label={t('login.logout')}
            class="hover:text-danger"
          >
            <IconLogout size={15} />
          </IconButton>
        </Show>
      </>
    )

    return (
      <div class="selection:bg-accent/25">
        <Toaster />
        <ModalHost />
        <div inert={auth.checked() && !auth.authenticated() ? true : undefined}>
        <AppShell
          breakpoint="md"
          ambient
          stickyTopBar
          collapseStorageKey="cyrene-subrefine-sidebar-collapsed"
          brand={<Brand />}
          collapsedBrand={<SubrefineLogo class="w-8 h-8 shrink-0" />}
          nav={navItems()}
          renderNavLink={ctx => (
            <A
              href={ctx.item.href!}
              end={ctx.item.href === '/'}
              aria-current={ctx.item.active ? 'page' : undefined}
              onClick={ctx.onClick}
              class={ctx.class}
            >
              {ctx.children}
            </A>
          )}
          sidebarFooter={
            <div class="w-full flex items-center justify-between gap-1">
              <div class="flex items-center gap-1">
                <ThemeToggle />
                <LanguageToggle />
              </div>
              <A
                href="/settings"
                class="flex h-9 w-9 items-center justify-center rounded-control text-muted hover:text-foreground hover:bg-hover transition-colors"
                title={t('nav.settings')}
                aria-label={t('nav.settings')}
              >
                <IconSettings size={16} />
              </A>
            </div>
          }
          topBar={<TopBar />}
          topBarClass="h-13 px-3 sm:px-4 mb-6"
          contentClass="max-w-7xl w-full mx-auto px-4 lg:px-8 pt-3 pb-6 lg:pb-8"
        >
          <Suspense fallback={
            <div class="space-y-5" role="status" aria-label={t('common.loading')} aria-busy="true">
              <Skeleton class="h-7 w-40" />
              <Skeleton class="h-48 w-full" />
            </div>
          }>
            {props.children}
          </Suspense>
          <BackToTop />
        </AppShell>
        </div>

        {/* Password-session gate. The shell above is inert while it shows,
            so keyboard focus cannot escape into the blurred background. */}
        <Show when={auth.checked() && !auth.authenticated()}>
          <LoginModal />
        </Show>
      </div>
    )
  }

  return (
    <HashRouter root={Layout}>
      <Route path="/" component={Home} />
      <Route path="/subscriptions" component={Subscriptions} />
      <Route path="/keys" component={Keys} />
      <Route path="/settings" component={Settings} />
      <Route path="*" component={Home} />
    </HashRouter>
  )
}

export default App
