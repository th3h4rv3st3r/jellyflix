import { useEffect, useMemo, useRef, useState } from 'react';
import { Navigate, useNavigate } from 'react-router-dom';
import { Eye, EyeOff, Plus, User as UserIcon, X } from 'lucide-react';
import { useAuthSession } from '@/lib/auth/session';
import { useAuthenticate } from '@/lib/api/hooks';
import { getUserImageUrl } from '@/lib/utils/image';
import { loadSavedProfiles, removeSavedProfile, type SavedProfile } from '@/lib/utils/profiles';
import landingLogo from '../../../../logo.svg';

type LoginDialogMode = 'saved' | 'manual' | null;

function ProfileArt({
  size = 'tile',
}: {
  size?: 'tile' | 'compact';
}) {
  const compact = size === 'compact';

  return (
    <div
      className={`relative flex items-center justify-center overflow-hidden ${
        compact ? 'h-16 w-16 rounded-[1.2rem]' : 'h-[180px] w-[180px] rounded-[1.8rem]'
      }`}
    >
      <div className="absolute inset-0 rounded-[inherit] border border-white/8 bg-black" />
      <div className="absolute inset-[1px] rounded-[inherit] border border-white/5" />
      <UserIcon className={`relative z-10 text-white/52 ${compact ? 'h-5 w-5' : 'h-11 w-11'}`} strokeWidth={1.7} />
    </div>
  );
}

function ManualProfileBadge() {
  return (
    <div className="flex h-16 w-16 items-center justify-center rounded-[1.2rem] border border-white/10 bg-[#1a1a1a] shadow-[inset_0_1px_0_rgba(255,255,255,0.04)]">
      <UserIcon className="h-5 w-5 text-white/52" />
    </div>
  );
}

function LoginDialog({
  mode,
  savedProfile,
  username,
  password,
  showPassword,
  isPending,
  isError,
  onUsernameChange,
  onPasswordChange,
  onTogglePassword,
  onClose,
  onSubmit,
}: {
  mode: Exclude<LoginDialogMode, null>;
  savedProfile: SavedProfile | null;
  username: string;
  password: string;
  showPassword: boolean;
  isPending: boolean;
  isError: boolean;
  onUsernameChange: (value: string) => void;
  onPasswordChange: (value: string) => void;
  onTogglePassword: () => void;
  onClose: () => void;
  onSubmit: (event: React.FormEvent<HTMLFormElement>) => void;
}) {
  const passwordRef = useRef<HTMLInputElement>(null);
  const usernameRef = useRef<HTMLInputElement>(null);
  const usingSavedProfile = mode === 'saved' ? savedProfile : null;

  useEffect(() => {
    if (usingSavedProfile) {
      passwordRef.current?.focus();
      return;
    }
    usernameRef.current?.focus();
  }, [usingSavedProfile]);

  useEffect(() => {
    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        onClose();
      }
    };

    window.addEventListener('keydown', handleKeyDown);
    return () => window.removeEventListener('keydown', handleKeyDown);
  }, [onClose]);

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/72 px-4 backdrop-blur-md"
      onClick={onClose}
    >
      <div
        className="w-full max-w-md rounded-[2rem] border border-white/10 bg-[#141414]/96 p-6 shadow-[0_24px_80px_rgba(0,0,0,0.55)] md:p-7"
        onClick={(event) => event.stopPropagation()}
      >
        <div className="mb-6 flex items-start justify-between gap-4">
          <div className="flex items-center gap-4">
            <div className="shrink-0">
              {usingSavedProfile?.imageTag ? (
                <img
                  src={getUserImageUrl(usingSavedProfile.id, usingSavedProfile.imageTag, 160)}
                  alt={usingSavedProfile.name}
                  className="h-16 w-16 rounded-[1.2rem] object-cover"
                />
              ) : usingSavedProfile ? (
                <ProfileArt size="compact" />
              ) : (
                <ManualProfileBadge />
              )}
            </div>
            <div>
              <p className="text-[11px] uppercase tracking-[0.22em] text-white/36">
                {usingSavedProfile ? 'Saved profile' : 'New account'}
              </p>
              <h2 className="mt-1 text-2xl font-semibold text-white">
                {usingSavedProfile ? usingSavedProfile.name : 'Entrar'}
              </h2>
              <p className="mt-1 text-sm text-white/52">
                {usingSavedProfile
                  ? 'Confirme a senha para continuar.'
                  : 'Use usuário e senha para adicionar uma nova sessão neste dispositivo.'}
              </p>
            </div>
          </div>

          <button
            type="button"
            onClick={onClose}
            className="rounded-xl p-2 text-white/56 transition-colors hover:bg-white/8 hover:text-white"
            aria-label="Fechar login"
          >
            <X className="h-5 w-5" />
          </button>
        </div>

        <form onSubmit={onSubmit} className="space-y-4">
          {!usingSavedProfile && (
            <div>
              <label htmlFor="username" className="mb-2 block text-sm text-white/62">
                Username
              </label>
              <input
                ref={usernameRef}
                id="username"
                type="text"
                value={username}
                onChange={(event) => onUsernameChange(event.target.value)}
                className="w-full rounded-2xl border border-white/12 bg-white/[0.05] px-4 py-3 text-white placeholder-white/28 transition-colors focus:border-netflix-red focus:outline-none"
                placeholder="Enter your username"
                autoComplete="username"
                required
              />
            </div>
          )}

          <div className="relative">
            <label htmlFor="password" className="mb-2 block text-sm text-white/62">
              Password
            </label>
            <input
              ref={passwordRef}
              id="password"
              type={showPassword ? 'text' : 'password'}
              value={password}
              onChange={(event) => onPasswordChange(event.target.value)}
              className="w-full rounded-2xl border border-white/12 bg-white/[0.05] px-4 py-3 pr-12 text-white placeholder-white/28 transition-colors focus:border-netflix-red focus:outline-none"
              placeholder="Enter your password"
              autoComplete="current-password"
              required
            />
            <button
              type="button"
              onClick={onTogglePassword}
              className="absolute right-3 top-10 p-1 text-white/45 transition-colors hover:text-white"
              aria-label={showPassword ? 'Ocultar senha' : 'Mostrar senha'}
            >
              {showPassword ? <EyeOff className="h-5 w-5" /> : <Eye className="h-5 w-5" />}
            </button>
          </div>

          {isError && (
            <p className="rounded-2xl border border-red-500/24 bg-red-500/10 px-4 py-3 text-sm text-red-200">
              Invalid username or password.
            </p>
          )}

          <div className="flex gap-3 pt-2">
            <button
              type="submit"
              disabled={isPending}
              className="inline-flex flex-1 items-center justify-center rounded-xl border border-netflix-red/30 bg-netflix-red px-5 py-3 font-semibold text-white transition-colors hover:bg-netflix-red-hover disabled:cursor-not-allowed disabled:opacity-55"
            >
              {isPending ? 'Entrando...' : 'Entrar'}
            </button>

            <button
              type="button"
              onClick={onClose}
              className="inline-flex items-center justify-center rounded-xl border border-white/14 bg-white/[0.04] px-5 py-3 font-medium text-white/82 transition-colors hover:bg-white/[0.08]"
            >
              Cancelar
            </button>
          </div>
        </form>
      </div>
    </div>
  );
}

export function Login() {
  const navigate = useNavigate();
  const [profileBootstrap] = useState(() => {
    const profiles = loadSavedProfiles();
    return {
      profiles,
      selectedProfileId: profiles[0]?.id ?? null,
    };
  });
  const [savedProfiles, setSavedProfiles] = useState<SavedProfile[]>(() => profileBootstrap.profiles);
  const [dialogMode, setDialogMode] = useState<LoginDialogMode>(null);
  const [selectedProfileId, setSelectedProfileId] = useState<string | null>(() => profileBootstrap.selectedProfileId);
  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [showPassword, setShowPassword] = useState(false);
  const auth = useAuthenticate();
  const { token } = useAuthSession();
  const hasToken = Boolean(token);
  const selectedProfile = useMemo(
    () => savedProfiles.find((profile) => profile.id === selectedProfileId) ?? null,
    [savedProfiles, selectedProfileId],
  );

  if (hasToken) {
    return <Navigate to="/" replace />;
  }

  const closeDialog = () => {
    setDialogMode(null);
    setPassword('');
    setShowPassword(false);
  };

  const openProfileDialog = (profileId: string) => {
    setSelectedProfileId(profileId);
    const profile = savedProfiles.find((candidate) => candidate.id === profileId);
    setUsername(profile?.name ?? '');
    setPassword('');
    setShowPassword(false);
    setDialogMode('saved');
  };

  const openManualDialog = () => {
    setUsername('');
    setPassword('');
    setShowPassword(false);
    setDialogMode('manual');
  };

  const handleRemoveSavedProfile = (profileId: string) => {
    removeSavedProfile(profileId);
    const nextProfiles = loadSavedProfiles();
    setSavedProfiles(nextProfiles);
    setSelectedProfileId((current) => {
      if (current && current !== profileId) {
        return current;
      }
      return nextProfiles[0]?.id ?? null;
    });
    if (selectedProfileId === profileId && dialogMode === 'saved') {
      closeDialog();
    }
  };

  const handleSubmit = async (event: React.FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    try {
      await auth.mutateAsync({ username, password });
      const nextProfiles = loadSavedProfiles();
      setSavedProfiles(nextProfiles);
      setSelectedProfileId(nextProfiles[0]?.id ?? null);
      navigate('/');
    } catch {
      // handled by mutation state
    }
  };

  return (
    <div className="relative min-h-screen overflow-hidden bg-netflix-black text-white">
      <div className="absolute inset-0 bg-[radial-gradient(ellipse_at_50%_-10%,rgba(170,45,68,0.24),transparent_58%),radial-gradient(ellipse_at_50%_6%,rgba(255,120,86,0.08),transparent_38%),linear-gradient(180deg,#161619_0%,#101012_42%,#080809_100%)]" />
      <div className="absolute inset-0 bg-[linear-gradient(180deg,rgba(255,255,255,0.038)_0%,rgba(255,255,255,0.012)_18%,transparent_42%,transparent_100%)]" />
      <div className="absolute left-1/2 top-[-15rem] h-[54rem] w-[54rem] -translate-x-1/2 rounded-full bg-[#a7344c]/12 blur-[235px]" />
      <div className="absolute inset-0 bg-[radial-gradient(circle_at_50%_0%,rgba(255,255,255,0.03),transparent_34%)]" />

      <div className="relative z-10 flex min-h-screen flex-col px-6 py-8 md:px-12">
        <div className="flex items-center justify-between">
          {savedProfiles.length > 0 ? (
            <img
              src={landingLogo}
              alt="Jellyflix"
              className="h-auto w-[7.8rem]"
              draggable={false}
            />
          ) : (
            <div />
          )}
        </div>

        <div className="mx-auto flex w-full max-w-5xl flex-1 items-center justify-center">
          <div className="w-full">
            {savedProfiles.length > 0 ? (
              <div className="mx-auto flex max-w-3xl flex-col items-center text-center">
                <h1 className="text-4xl font-black tracking-[-0.05em] md:text-6xl">Quem vai assistir?</h1>
                <div className="mt-12 flex flex-wrap items-start justify-center gap-6">
                  {savedProfiles.map((profile) => (
                    <div key={profile.id} className="group relative flex w-[180px] flex-col items-center text-center">
                      <button
                        type="button"
                        onClick={() => openProfileDialog(profile.id)}
                        className="flex w-full flex-col items-center text-center"
                      >
                        <div className="relative flex h-[180px] w-[180px] items-center justify-center overflow-hidden rounded-[1.8rem] border border-white/10 bg-white/[0.06] shadow-[0_20px_60px_rgba(0,0,0,0.45)] transition-transform duration-300 group-hover:scale-[1.03] group-hover:border-white/20">
                          {profile.imageTag ? (
                            <img
                              src={getUserImageUrl(profile.id, profile.imageTag, 320)}
                              alt={profile.name}
                              className="h-full w-full object-cover"
                            />
                          ) : (
                            <ProfileArt />
                          )}
                        </div>
                        <span className="mt-4 text-lg font-medium text-white/92">{profile.name}</span>
                      </button>
                      <button
                        type="button"
                        onClick={(event) => {
                          event.stopPropagation();
                          handleRemoveSavedProfile(profile.id);
                        }}
                        className="absolute right-2 top-2 z-10 rounded-full border border-white/12 bg-black/58 p-1.5 text-white/68 opacity-0 transition-all hover:bg-black/78 hover:text-white group-hover:opacity-100"
                        aria-label={`Remove saved profile for ${profile.name}`}
                      >
                        <X className="h-4 w-4" />
                      </button>
                    </div>
                  ))}

                  <button
                    type="button"
                    onClick={openManualDialog}
                    className="group flex w-[180px] flex-col items-center text-center"
                  >
                    <div className="flex h-[180px] w-[180px] items-center justify-center rounded-[1.8rem] border border-dashed border-white/16 bg-white/[0.03] transition-colors duration-300 group-hover:border-white/28 group-hover:bg-white/[0.06]">
                      <Plus className="h-10 w-10 text-white/72" />
                    </div>
                    <span className="mt-4 text-lg font-medium text-white/72">Adicionar</span>
                  </button>
                </div>
              </div>
            ) : (
              <div className="mx-auto flex max-w-lg flex-col items-center text-center">
                <img
                  src={landingLogo}
                  alt="Jellyflix"
                  className="h-auto w-[min(34rem,78vw)]"
                  draggable={false}
                />
                <button
                  type="button"
                  onClick={openManualDialog}
                  className="mt-8 inline-flex items-center justify-center rounded-xl border border-netflix-red/30 bg-netflix-red px-6 py-3 text-sm font-semibold text-white transition-colors hover:bg-netflix-red-hover"
                >
                  Entrar
                </button>
              </div>
            )}
          </div>
        </div>
      </div>

      {dialogMode && (
        <LoginDialog
          mode={dialogMode}
          savedProfile={selectedProfile}
          username={username}
          password={password}
          showPassword={showPassword}
          isPending={auth.isPending}
          isError={auth.isError}
          onUsernameChange={setUsername}
          onPasswordChange={setPassword}
          onTogglePassword={() => setShowPassword((value) => !value)}
          onClose={closeDialog}
          onSubmit={handleSubmit}
        />
      )}
    </div>
  );
}
