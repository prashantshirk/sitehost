import { lazy, Suspense, useEffect, useState, type ReactNode } from 'react';
import { Link, Navigate, NavLink, Outlet, Route, Routes, useLocation, useMatch, useNavigate, useParams } from 'react-router-dom';
import { LogOut, Moon, Search, Settings, Sun, User as UserIcon } from 'lucide-react';
import { useAuth } from './lib/auth';
import { useTheme } from './lib/theme';
import { endpoints } from './lib/api';
import { Spinner, useAsync } from './components/shared';
import { CommandMenu } from './components/shell/CommandMenu';
import { NotificationBell } from './components/shell/NotificationBell';
import { ProjectSwitcher } from './components/shell/ProjectSwitcher';
import { useDocumentTitle } from './components/shell/useDocumentTitle';
import { LogoMark } from './components/Logo';
import { Avatar, AvatarFallback, AvatarImage } from './components/ui/avatar';
import { Button } from './components/ui/button';
import {
  DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuLabel,
  DropdownMenuSeparator, DropdownMenuTrigger,
} from './components/ui/dropdown-menu';
const Login = lazy(() => import('./pages/Login'));
const Overview = lazy(() => import('./pages/Overview'));
const Projects = lazy(() => import('./pages/Projects'));
const NewProject = lazy(() => import('./pages/NewProject'));
const ProjectDetail = lazy(() => import('./pages/ProjectDetail'));
const DeploymentDetail = lazy(() => import('./pages/DeploymentDetail'));
const Deployments = lazy(() => import('./pages/Deployments'));
const Notifications = lazy(() => import('./pages/Notifications'));
const Account = lazy(() => import('./pages/Account'));
const Admin = lazy(() => import('./pages/Admin'));
const ResetPassword = lazy(() => import('./pages/ResetPassword'));

const isMac = /mac|iphone|ipad/i.test(navigator.platform);
const shortcut = isMac ? '⌘K' : 'Ctrl K';

const PAGE_TITLES: Record<string, string> = {
  '/': 'Overview', '/projects': 'Projects', '/projects/new': 'New project', '/deployments': 'Deployments',
  '/notifications': 'Notifications', '/account': 'Settings', '/settings': 'Settings', '/admin': 'Admin',
};

function Titled({ title, children }: { title: string; children: ReactNode }) {
  useDocumentTitle(title);
  return children;
}

function ProjectRoute() {
  const { id } = useParams();
  return <ProjectDetail key={id} />;
}

function RequireAuth() {
  const { user, loading } = useAuth();
  const location = useLocation();
  if (loading) return <main className="mx-auto max-w-[1200px] px-6"><Spinner label="Loading SiteHost…" /></main>;
  if (!user) return <Navigate to="/login" replace state={{ from: location.pathname + location.search }} />;
  return <Layout />;
}

function Layout() {
  const { user, signOut } = useAuth();
  const { resolved, toggle } = useTheme();
  const navigate = useNavigate();
  const [cmdOpen, setCmdOpen] = useState(false);
  const { pathname } = useLocation();
  const match = useMatch('/projects/:id')?.params.id;
  const projectId = match === 'new' ? undefined : match;
  const projects = useAsync(() => (projectId ? endpoints.projects() : Promise.resolve([])), [projectId]);
  const projectName = projects.data?.find((p) => p.id === projectId)?.name;
  const path = pathname.replace(/(.)\/$/, '$1');
  useDocumentTitle(projectId ? projectName ?? 'Project'
    : PAGE_TITLES[path] ?? (path.startsWith('/deployments/') ? 'Deployment' : 'SiteHost'));

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault(); setCmdOpen((o) => !o);
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, []);

  const tabs = [
    { to: '/', label: 'Overview', end: true },
    { to: '/projects', label: 'Projects', end: false },
    { to: '/deployments', label: 'Deployments', end: false },
    { to: '/notifications', label: 'Notifications', end: false },
    ...(user?.role === 'admin' ? [{ to: '/admin', label: 'Admin', end: false }] : []),
  ];
  const initials = (user?.name || user?.email || '?').trim().slice(0, 2).toUpperCase();

  return (
    <div className="flex min-h-screen flex-col">
      <a href="#main" className="sr-only focus:not-sr-only focus:absolute focus:left-4 focus:top-4 focus:z-50 focus:rounded-md focus:bg-background focus:px-3 focus:py-2 focus:text-sm focus:shadow">
        Skip to content
      </a>
      <header className="sticky top-0 z-40 border-b bg-background/95 backdrop-blur">
        <div className="mx-auto flex h-16 max-w-[1200px] items-center gap-2 px-4 sm:gap-4 sm:px-6">
          <Link to="/" className="flex shrink-0 items-center gap-2.5" aria-label="SiteHost home">
            <LogoMark className="h-6 w-6" />
            <span className={`text-[15px] font-semibold tracking-tight ${projectId ? 'hidden sm:inline' : ''}`}>SiteHost</span>
          </Link>
          <span className="hidden text-muted-foreground/50 sm:block" aria-hidden>/</span>
          <span className="hidden items-center gap-2 px-2 py-1.5 text-sm sm:flex" aria-label="Current account">
            <Avatar className="h-5 w-5">
              {user?.avatarUrl && <AvatarImage src={user.avatarUrl} alt={user.name || user.email} className="object-cover" />}
              <AvatarFallback className="text-[10px]">{initials}</AvatarFallback>
            </Avatar>
            <span className={`max-w-40 truncate font-medium ${projectId ? 'hidden lg:inline' : ''}`}>{user?.name || user?.email}</span>
          </span>
          {projectId && <ProjectSwitcher projects={projects.data ?? []} currentId={projectId} onOpen={projects.reload} />}

          <div className="ml-auto flex shrink-0 items-center gap-0.5 sm:gap-1.5">
            <button type="button" onClick={() => setCmdOpen(true)}
              className="hidden h-8 w-56 items-center gap-2 rounded-md border bg-background px-2.5 text-sm text-muted-foreground transition-colors hover:border-foreground/30 md:flex"
              aria-label={`Search (${shortcut})`}>
              <Search className="h-3.5 w-3.5" aria-hidden />
              <span className="flex-1 text-left">Search…</span>
              <kbd className="rounded border bg-muted px-1 font-mono text-[11px]">{shortcut}</kbd>
            </button>
            <Button variant="ghost" size="icon" className="md:hidden" aria-label="Search" onClick={() => setCmdOpen(true)}>
              <Search />
            </Button>
            <Button variant="ghost" size="icon" aria-label={resolved === 'dark' ? 'Switch to light mode' : 'Switch to dark mode'} onClick={toggle}>
              {resolved === 'dark' ? <Sun /> : <Moon />}
            </Button>
            <NotificationBell />
            <DropdownMenu>
              <DropdownMenuTrigger asChild>
                <button type="button" aria-label="Account menu" className="ml-1 rounded-full focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring">
                  <Avatar>
                    {user?.avatarUrl && <AvatarImage src={user.avatarUrl} alt={user.name || user.email} className="object-cover" />}
                    <AvatarFallback>{initials}</AvatarFallback>
                  </Avatar>
                </button>
              </DropdownMenuTrigger>
              <DropdownMenuContent align="end" className="w-56">
                <DropdownMenuLabel>
                  <span className="block truncate">{user?.name || 'Account'}</span>
                  <span className="block truncate text-xs font-normal text-muted-foreground">{user?.email}</span>
                </DropdownMenuLabel>
                <DropdownMenuSeparator />
                <DropdownMenuItem onSelect={() => navigate('/account')}><UserIcon /> Profile</DropdownMenuItem>
                <DropdownMenuItem onSelect={() => navigate('/account')}><Settings /> Settings</DropdownMenuItem>
                <DropdownMenuSeparator />
                <DropdownMenuItem onSelect={async () => { await signOut(); navigate('/login'); }}>
                  <LogOut /> Log out
                </DropdownMenuItem>
              </DropdownMenuContent>
            </DropdownMenu>
          </div>
        </div>
        <nav className="mx-auto max-w-[1200px] px-4 sm:px-6" aria-label="Primary">
          <ul className="-mb-px flex gap-1 overflow-x-auto">
            {tabs.map((t) => (
              <li key={t.to}>
                <NavLink to={t.to} end={t.end}
                  className={({ isActive }) =>
                    `relative block whitespace-nowrap px-3 py-2.5 text-sm transition-colors after:absolute after:inset-x-2 after:bottom-0 after:h-px after:transition-colors ${isActive ? 'font-medium text-foreground after:bg-foreground' : 'text-muted-foreground after:bg-transparent hover:text-foreground'}`}>
                  {t.label}
                </NavLink>
              </li>
            ))}
          </ul>
        </nav>
      </header>

      <main id="main" className="mx-auto w-full max-w-[1200px] flex-1 px-4 py-8 sm:px-6">
        {user && !user.emailVerified && (
          <p className="mb-5 rounded-md border border-amber-600/30 bg-amber-500/10 px-3 py-2 text-sm text-amber-700 dark:text-amber-400" role="alert">
            Please verify your email address — check your inbox for the verification link.
          </p>
        )}
        <Suspense fallback={<Spinner label="Loading…" />}><Outlet /></Suspense>
      </main>
      <footer className="border-t py-6">
        <p className="mx-auto flex max-w-[1200px] items-center gap-2 px-4 text-xs text-muted-foreground sm:px-6">
          <LogoMark className="h-3.5 w-3.5" /> SiteHost — local-first static hosting.
        </p>
      </footer>
      <CommandMenu open={cmdOpen} onOpenChange={setCmdOpen} />
    </div>
  );
}

function RequireAdmin() {
  const { user } = useAuth();
  if (user?.role !== 'admin') return <Navigate to="/" replace />;
  return <Admin />;
}

export default function App() {
  return (
    <Routes>
      <Route path="/login" element={<Titled title="Log in"><Suspense fallback={<Spinner label="Loading…" />}><Login /></Suspense></Titled>} />
      <Route path="/reset-password" element={<Titled title="Reset password"><Suspense fallback={<Spinner label="Loading…" />}><ResetPassword /></Suspense></Titled>} />
      <Route element={<RequireAuth />}>
        <Route index element={<Overview />} />
        <Route path="projects" element={<Projects />} />
        <Route path="projects/new" element={<NewProject />} />
        <Route path="projects/:id" element={<ProjectRoute />} />
        <Route path="deployments" element={<Deployments />} />
        <Route path="deployments/:id" element={<DeploymentDetail />} />
        <Route path="notifications" element={<Notifications />} />
        <Route path="account" element={<Account />} />
        <Route path="settings" element={<Account />} />
        <Route path="admin" element={<RequireAdmin />} />
        <Route path="*" element={<Navigate to="/" replace />} />
      </Route>
    </Routes>
  );
}
