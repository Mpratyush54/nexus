import { BrowserRouter, Navigate, Route, Routes, useLocation } from "react-router-dom";
import { lazy, Suspense, useEffect, type ReactNode } from "react";
import { routeTitle } from "@/lib/route-title";
import { AppShell } from "@/components/AppShell";
import { AppProviders } from "@/providers/AppProviders";
import { GuestRoute, ProtectedRoute } from "@/routes/guards";
import { HomeRedirect } from "@/routes/HomeRedirect";
import { AppErrorBoundary, BootSplash, HandoffCover } from "@/auth/edge";

// Every route page is its own chunk, so /login does not download the chat UI.
const ActivityPage = lazy(() => import("@/pages/ActivityPage").then((m) => ({ default: m.ActivityPage })));
const AdminPage = lazy(() => import("@/pages/AdminPage").then((m) => ({ default: m.AdminPage })));
const AuthLayout = lazy(() => import("@/auth/AuthLayout").then((m) => ({ default: m.AuthLayout })));
const ChatsPage = lazy(() => import("@/pages/ChatsPage").then((m) => ({ default: m.ChatsPage })));
const CliAuthPage = lazy(() => import("@/pages/CliAuthPage").then((m) => ({ default: m.CliAuthPage })));
const ConnectPage = lazy(() => import("@/pages/ConnectPage").then((m) => ({ default: m.ConnectPage })));
const DevicesPage = lazy(() => import("@/pages/DevicesPage").then((m) => ({ default: m.DevicesPage })));
const DashboardPage = lazy(() => import("@/pages/DashboardPage").then((m) => ({ default: m.DashboardPage })));
const ForgotPasswordPage = lazy(() => import("@/pages/ForgotPasswordPage").then((m) => ({ default: m.ForgotPasswordPage })));
const LoginPage = lazy(() => import("@/pages/LoginPage").then((m) => ({ default: m.LoginPage })));
const MemoryPage = lazy(() => import("@/pages/MemoryPage").then((m) => ({ default: m.MemoryPage })));
const NotificationsPage = lazy(() => import("@/pages/NotificationsPage").then((m) => ({ default: m.NotificationsPage })));
const OnboardingPage = lazy(() => import("@/pages/OnboardingPage").then((m) => ({ default: m.OnboardingPage })));
const NotFoundPage = lazy(() => import("@/pages/NotFoundPage").then((m) => ({ default: m.NotFoundPage })));
const OrgPage = lazy(() => import("@/pages/OrgPage").then((m) => ({ default: m.OrgPage })));
const ProjectsPage = lazy(() => import("@/pages/ProjectsPage").then((m) => ({ default: m.ProjectsPage })));
const SettingsPage = lazy(() => import("@/pages/SettingsPage").then((m) => ({ default: m.SettingsPage })));
const SignupPage = lazy(() => import("@/pages/SignupPage").then((m) => ({ default: m.SignupPage })));
const TeamPage = lazy(() => import("@/pages/TeamPage").then((m) => ({ default: m.TeamPage })));

/**
 * `basename` and `demo` are set only by src/demo/boot.tsx, which mounts the
 * same routes under /demo on sample data.
 */
export default function App({ basename, demo = false }: { basename?: string; demo?: boolean } = {}) {
  return (
    <AppProviders>
      <BrowserRouter basename={basename}>
        <RouteTitle demo={demo} />
        <RoutedBoundary>
          <Suspense fallback={<BootSplash />}>
            <Routes>
              <Route path="/" element={demo ? <Navigate to="/app/dashboard" replace /> : <HomeRedirect />} />
              <Route path="/cli/auth" element={<CliAuthPage />} />

              <Route element={<GuestRoute />}>
                <Route element={<AuthLayout />}>
                  <Route path="/login" element={<LoginPage />} />
                  <Route path="/signup" element={<SignupPage />} />
                  <Route path="/forgot-password" element={<ForgotPasswordPage />} />
                </Route>
              </Route>

              <Route element={<ProtectedRoute />}>
                <Route path="/app" element={<AppShell />}>
                  <Route index element={<Navigate to="dashboard" replace />} />
                  <Route path="connect" element={<ConnectPage />} />
                  <Route path="onboarding" element={<OnboardingPage />} />
                  <Route path="dashboard" element={<DashboardPage />} />
                  <Route path="timeline" element={<ChatsPage />} />
                  <Route path="chats" element={<ChatsPage />} />
                  <Route path="devices" element={<DevicesPage />} />
                  {/* Folded pages keep their URLs and land on their new home. */}
                  <Route path="teleport" element={<Navigate to="/app/devices#sent-to-you" replace />} />
                  <Route path="memory" element={<MemoryPage />} />
                  <Route path="agents" element={<Navigate to="/app/activity?advanced=agents" replace />} />
                  <Route path="team" element={<TeamPage />} />
                  <Route path="projects" element={<ProjectsPage />} />
                  <Route path="org" element={<OrgPage />} />
                  <Route path="org/:orgId" element={<OrgPage />} />
                  <Route path="branches" element={<Navigate to="/app/memory?advanced=overlays" replace />} />
                  <Route path="sessions" element={<Navigate to="/app/devices?advanced=sessions" replace />} />
                  <Route path="activity" element={<ActivityPage />} />
                  <Route path="notifications" element={<NotificationsPage />} />
                  <Route path="admin" element={<AdminPage />} />
                  <Route path="settings" element={<SettingsPage />} />
                  <Route path="*" element={<Navigate to="/app/dashboard" replace />} />
                </Route>
              </Route>

              <Route path="*" element={<NotFoundPage />} />
            </Routes>
          </Suspense>
        </RoutedBoundary>
        <HandoffCover />
      </BrowserRouter>
    </AppProviders>
  );
}

/** Keeps the tab title in step with the page. */
function RouteTitle({ demo }: { demo: boolean }) {
  const { pathname } = useLocation();
  useEffect(() => {
    document.title = routeTitle(pathname, demo);
  }, [pathname, demo]);
  return null;
}

/** Resets the error screen when the user navigates somewhere else. */
function RoutedBoundary({ children }: { children: ReactNode }) {
  const { pathname } = useLocation();
  return <AppErrorBoundary resetKey={pathname}>{children}</AppErrorBoundary>;
}
