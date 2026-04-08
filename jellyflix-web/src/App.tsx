import { lazy, Suspense } from 'react';
import { Routes, Route } from 'react-router-dom';
import { UserLayout } from './apps/user/components/layout/UserLayout';
import { AdminLayout } from './apps/admin/components/AdminLayout';
import { ErrorBoundary } from './lib/components/ErrorBoundary';
import { Login } from './apps/user/pages/Login';
import { NotFound } from './apps/user/pages/NotFound';

const Home = lazy(() => import('./apps/user/pages/Home').then((module) => ({ default: module.Home })));
const Details = lazy(() => import('./apps/user/pages/Details').then((module) => ({ default: module.Details })));
const Player = lazy(() => import('./apps/user/pages/Player').then((module) => ({ default: module.Player })));
const Search = lazy(() => import('./apps/user/pages/Search').then((module) => ({ default: module.Search })));
const Watchlist = lazy(() => import('./apps/user/pages/Watchlist').then((module) => ({ default: module.Watchlist })));
const Account = lazy(() => import('./apps/user/pages/Account').then((module) => ({ default: module.Account })));
const Dashboard = lazy(() => import('./apps/admin/pages/Dashboard').then((module) => ({ default: module.Dashboard })));
const Users = lazy(() => import('./apps/admin/pages/Users').then((module) => ({ default: module.Users })));
const Libraries = lazy(() => import('./apps/admin/pages/Libraries').then((module) => ({ default: module.Libraries })));
const Ingestion = lazy(() => import('./apps/admin/pages/Ingestion').then((module) => ({ default: module.Ingestion })));
const Settings = lazy(() => import('./apps/admin/pages/Settings').then((module) => ({ default: module.Settings })));

function PageLoader() {
  return (
    <div className="flex min-h-[60vh] items-center justify-center">
      <div className="h-8 w-8 animate-spin rounded-full border-2 border-netflix-red border-t-transparent" />
    </div>
  );
}

function LazyPage({ children }: { children: React.ReactNode }) {
  return (
    <ErrorBoundary>
      <Suspense fallback={<PageLoader />}>
        {children}
      </Suspense>
    </ErrorBoundary>
  );
}

export function App() {
  return (
    <ErrorBoundary>
      <Routes>
        <Route path="/login" element={<Login />} />
        <Route element={<UserLayout />}>
          <Route path="/" element={<LazyPage><Home /></LazyPage>} />
          <Route path="/search" element={<LazyPage><Search /></LazyPage>} />
          <Route path="/watchlist" element={<LazyPage><Watchlist /></LazyPage>} />
          <Route path="/account" element={<LazyPage><Account /></LazyPage>} />
          <Route path="/details/:id" element={<LazyPage><Details /></LazyPage>} />
          <Route path="/player/:id" element={<LazyPage><Player /></LazyPage>} />
        </Route>
        <Route path="/admin" element={<AdminLayout />}>
          <Route index element={<LazyPage><Dashboard /></LazyPage>} />
          <Route path="users" element={<LazyPage><Users /></LazyPage>} />
          <Route path="libraries" element={<LazyPage><Libraries /></LazyPage>} />
          <Route path="ingestion" element={<LazyPage><Ingestion /></LazyPage>} />
          <Route path="settings" element={<LazyPage><Settings /></LazyPage>} />
        </Route>
        <Route path="*" element={<NotFound />} />
      </Routes>
    </ErrorBoundary>
  );
}
