import { Outlet, Link, Navigate, useLocation } from 'react-router-dom';
import { LayoutDashboard, Users, FolderOpen, Download, Settings, ArrowLeft } from 'lucide-react';
import { useAuthSession } from '@/lib/auth/session';
import { useUser } from '@/lib/api/hooks';

const navItems = [
  { to: '/admin', label: 'Dashboard', icon: LayoutDashboard },
  { to: '/admin/users', label: 'Users', icon: Users },
  { to: '/admin/libraries', label: 'Libraries', icon: FolderOpen },
  { to: '/admin/ingestion', label: 'Ingestion', icon: Download },
  { to: '/admin/settings', label: 'Settings', icon: Settings },
];

export function AdminLayout() {
  const location = useLocation();
  const authSession = useAuthSession();
  const token = authSession.token;
  const currentUserId = authSession.userId;
  const persistedAdminFlag = authSession.isAdmin;
  const { data: currentUser, isLoading } = useUser(currentUserId || undefined);
  const isAdmin = currentUser?.Policy.IsAdministrator ?? persistedAdminFlag;

  if (!token) {
    return <Navigate to="/login" replace />;
  }

  if (isLoading && currentUserId) {
    return (
      <div className="flex min-h-screen items-center justify-center bg-netflix-black">
        <div className="h-8 w-8 animate-spin rounded-full border-2 border-netflix-red border-t-transparent" />
      </div>
    );
  }

  if (!isAdmin) {
    return <Navigate to="/" replace />;
  }

  return (
    <div className="min-h-screen bg-netflix-black flex">
      {/* Sidebar */}
      <aside className="w-64 bg-netflix-dark border-r border-white/10 flex-none">
        <div className="p-4 border-b border-white/10">
          <Link to="/" className="flex items-center gap-2 text-white/70 hover:text-white transition-colors">
            <ArrowLeft className="w-4 h-4" />
            Voltar ao app
          </Link>
        </div>

        <nav className="p-4">
          <ul className="space-y-1">
            {navItems.map(({ to, label, icon: Icon }) => (
              <li key={to}>
                <Link
                  to={to}
                  className={`flex items-center gap-3 px-3 py-2 rounded text-sm transition-colors ${
                    location.pathname === to
                      ? 'bg-netflix-red text-white'
                      : 'text-white/70 hover:bg-white/10 hover:text-white'
                  }`}
                >
                  <Icon className="w-4 h-4" />
                  {label}
                </Link>
              </li>
            ))}
          </ul>
        </nav>
      </aside>

      {/* Main content */}
      <main className="flex-1 p-8 overflow-auto">
        <Outlet />
      </main>
    </div>
  );
}
