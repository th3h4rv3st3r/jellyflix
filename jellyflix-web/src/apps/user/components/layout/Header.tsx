import { useState, useEffect, useRef } from 'react';
import { Link, useNavigate } from 'react-router-dom';
import { Search, User, ChevronDown, LogOut, Settings, List, CircleUserRound } from 'lucide-react';
import { api } from '@/lib/api/client';
import { persistCurrentUser, useUser } from '@/lib/api/hooks';
import { clearStoredAuthSession, useAuthSession } from '@/lib/auth/session';
import { useUIStore } from '@/lib/store/ui';
import { getUserImageUrl } from '@/lib/utils/image';
import landingLogo from '../../../../../logo.svg';

export function Header() {
  const navigate = useNavigate();
  const { searchOpen, setSearchOpen, searchQuery, setSearchQuery, headerScrolled, setHeaderScrolled } = useUIStore();
  const [profileOpen, setProfileOpen] = useState(false);
  const profileMenuRef = useRef<HTMLDivElement>(null);
  const authSession = useAuthSession();
  const currentUserId = authSession.userId;
  const currentUserName = authSession.userName || 'Perfil';
  const currentUserImageTag = authSession.userImageTag || undefined;
  const persistedAdminFlag = authSession.isAdmin;
  const { data: currentUser } = useUser(currentUserId || undefined);
  const isAdmin = currentUser?.Policy.IsAdministrator ?? persistedAdminFlag;
  const effectiveUserName = currentUser?.Name || currentUserName;
  const effectiveImageTag = currentUser?.PrimaryImageTag || currentUserImageTag;

  useEffect(() => {
    const handleScroll = () => {
      setHeaderScrolled(window.scrollY > 10);
    };
    window.addEventListener('scroll', handleScroll, { passive: true });
    return () => window.removeEventListener('scroll', handleScroll);
  }, [setHeaderScrolled]);

  useEffect(() => {
    if (!currentUser) {
      return;
    }
    persistCurrentUser(currentUser);
  }, [currentUser]);

  useEffect(() => {
    if (!profileOpen) {
      return;
    }

    const handlePointerDown = (event: PointerEvent) => {
      const target = event.target as Node | null;
      if (target && profileMenuRef.current?.contains(target)) {
        return;
      }
      setProfileOpen(false);
    };

    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        setProfileOpen(false);
      }
    };

    window.addEventListener('pointerdown', handlePointerDown, true);
    window.addEventListener('keydown', handleKeyDown);
    return () => {
      window.removeEventListener('pointerdown', handlePointerDown, true);
      window.removeEventListener('keydown', handleKeyDown);
    };
  }, [profileOpen]);

  const handleSearchSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    if (searchQuery.trim()) {
      navigate(`/search?q=${encodeURIComponent(searchQuery.trim())}`);
      setSearchOpen(false);
    }
  };

  const handleLogout = async () => {
    try {
      await api.post<void>('/api/Sessions/Logout', null, { parseAs: 'none' });
    } catch {
      // Mesmo com falha de rede, limpamos o estado local para evitar sessões órfãs no cliente.
    } finally {
      setProfileOpen(false);
      clearStoredAuthSession();
      navigate('/login');
    }
  };

  return (
    <header
      className={`fixed top-0 left-0 right-0 z-50 transition-all duration-500 ${
        headerScrolled
          ? 'bg-netflix-black/95 backdrop-blur-sm shadow-lg'
          : 'bg-gradient-to-b from-netflix-black/80 to-transparent'
      }`}
    >
      <div className="flex items-center justify-between px-4 md:px-12 h-16">
        <div className="flex items-center gap-8">
          <Link to="/" className="block">
            <img
              src={landingLogo}
              alt="Jellyflix"
              className="h-auto w-[7.8rem]"
              draggable={false}
            />
          </Link>

          <nav className="hidden md:flex items-center gap-6">
            <Link to="/" className="text-sm text-white/80 hover:text-white transition-colors">
              Início
            </Link>
            <Link to="/watchlist" className="text-sm text-white/80 hover:text-white transition-colors">
              Minha Lista
            </Link>
          </nav>
        </div>

        <div className="flex items-center gap-4">
          {searchOpen ? (
            <form onSubmit={handleSearchSubmit} className="flex items-center">
              <input
                type="text"
                value={searchQuery}
                onChange={(e) => setSearchQuery(e.target.value)}
                placeholder="Títulos, gêneros, pessoas..."
                className="w-64 rounded-xl border border-white/30 bg-netflix-dark px-3 py-1.5 text-sm text-white placeholder-white/50 focus:border-white focus:outline-none md:w-80"
                autoFocus
                onBlur={() => !searchQuery && setSearchOpen(false)}
              />
            </form>
          ) : (
            <button
              onClick={() => setSearchOpen(true)}
              className="rounded-xl p-2 transition-colors hover:bg-white/10"
              aria-label="Search"
            >
              <Search className="w-5 h-5" />
            </button>
          )}

          <div ref={profileMenuRef} className="relative">
            <button
              onClick={() => setProfileOpen(!profileOpen)}
              className="flex items-center gap-2 rounded-xl p-1.5 transition-colors hover:bg-white/10"
            >
              <div className="flex h-8 w-8 items-center justify-center overflow-hidden rounded-lg bg-netflix-red">
                {currentUserId && effectiveImageTag ? (
                  <img
                    src={getUserImageUrl(currentUserId, effectiveImageTag, 64)}
                    alt={effectiveUserName}
                    className="h-full w-full object-cover"
                    loading="lazy"
                  />
                ) : (
                  <User className="w-4 h-4" />
                )}
              </div>
              <ChevronDown className="w-4 h-4 text-white/70" />
            </button>

            {profileOpen && (
              <div className="absolute right-0 top-full mt-2 w-48 rounded-2xl border border-white/10 bg-netflix-dark shadow-xl animate-scale-in">
                <div className="py-2">
                  <div className="px-4 pb-2 text-xs uppercase tracking-[0.18em] text-white/40">{effectiveUserName}</div>
                  <Link
                    to="/account"
                    className="flex items-center gap-3 px-4 py-2 text-sm hover:bg-white/10 transition-colors"
                    onClick={() => setProfileOpen(false)}
                  >
                    <CircleUserRound className="w-4 h-4" />
                    Account
                  </Link>
                  <Link
                    to="/watchlist"
                    className="flex items-center gap-3 px-4 py-2 text-sm hover:bg-white/10 transition-colors"
                    onClick={() => setProfileOpen(false)}
                  >
                    <List className="w-4 h-4" />
                    Minha Lista
                  </Link>
                  {isAdmin && (
                    <Link
                      to="/admin"
                      className="flex items-center gap-3 px-4 py-2 text-sm hover:bg-white/10 transition-colors"
                      onClick={() => setProfileOpen(false)}
                    >
                      <Settings className="w-4 h-4" />
                      Admin
                    </Link>
                  )}
                  <div className="border-t border-white/10 my-1" />
                  <button
                    onClick={handleLogout}
                    className="flex items-center gap-3 w-full px-4 py-2 text-sm hover:bg-white/10 transition-colors text-red-400"
                  >
                    <LogOut className="w-4 h-4" />
                    Sair
                  </button>
                </div>
              </div>
            )}
          </div>
        </div>
      </div>
    </header>
  );
}
