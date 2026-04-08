import { Navigate, Outlet, useLocation } from 'react-router-dom';
import { useEffect } from 'react';
import { useAuthSession } from '@/lib/auth/session';
import { Header } from './Header';
import { useUIStore } from '@/lib/store/ui';

export function UserLayout() {
  const location = useLocation();
  const { setHeaderScrolled } = useUIStore();
  const { token } = useAuthSession();
  const isPlayerRoute = location.pathname.startsWith('/player/') || location.pathname.startsWith('/watch/');

  useEffect(() => {
    window.scrollTo(0, 0);
    setHeaderScrolled(false);
  }, [location.pathname, setHeaderScrolled]);

  if (!token) {
    return <Navigate to="/login" replace />;
  }

  return (
    <div className="min-h-screen bg-netflix-black">
      {!isPlayerRoute && <Header />}
      <main className={isPlayerRoute ? '' : 'pb-20'}>
        <Outlet />
      </main>
    </div>
  );
}
