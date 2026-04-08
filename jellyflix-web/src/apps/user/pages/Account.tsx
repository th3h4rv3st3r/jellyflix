import {
  useEffect,
  useMemo,
  useRef,
  useState,
} from 'react';
import type { ChangeEvent, FormEvent } from 'react';
import { useQuery } from '@tanstack/react-query';
import { api } from '@/lib/api/client';
import { useAuthSession } from '@/lib/auth/session';
import {
  useChangePassword,
  useDeleteUserImage,
  useDisplayPreferences,
  useUpdateDisplayPreferences,
  useUpdateUserConfiguration,
  useUpdateUserProfile,
  useUploadUserImage,
} from '@/lib/api/hooks';
import type { DisplayPreferences, User } from '@/lib/api/types';
import { getUserImageUrl } from '@/lib/utils/image';
import {
  Camera,
  Check,
  ImageMinus,
  KeyRound,
  Loader2,
  Save,
  User as UserIcon,
} from 'lucide-react';
import { parseBooleanPref } from './player/utils';

const defaultPlayerCustomPrefs: Record<string, string> = {
  autoSkipIntro: 'false',
  autoSkipPreview: 'false',
  autoSkipOutro: 'false',
  showSkipOverlay: 'true',
};

function readSession() {
  try { return JSON.parse(localStorage.getItem('jellyflix_session') || '{}'); } catch { return {}; }
}

type Tab = 'profile' | 'password' | 'playback' | 'player';

const tabs: { id: Tab; label: string }[] = [
  { id: 'profile', label: 'Profile' },
  { id: 'password', label: 'Password' },
  { id: 'playback', label: 'Playback' },
  { id: 'player', label: 'Player' },
];

function Toggle({ label, checked, onChange }: { label: string; checked: boolean; onChange: (v: boolean) => void }) {
  return (
    <label className="flex cursor-pointer items-center justify-between gap-4 rounded-lg px-3 py-2.5 transition-colors hover:bg-white/[0.03]">
      <span className="text-sm text-white/70">{label}</span>
      <div
        role="switch"
        aria-checked={checked}
        tabIndex={0}
        onClick={() => onChange(!checked)}
        onKeyDown={(e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); onChange(!checked); } }}
        className={`relative h-5 w-9 shrink-0 rounded-full transition-colors ${checked ? 'bg-[#e50914]' : 'bg-white/15'}`}
      >
        <span className={`absolute top-0.5 h-4 w-4 rounded-full bg-white shadow transition-transform ${checked ? 'left-4' : 'left-0.5'}`} />
      </div>
    </label>
  );
}

function Input({ label, ...props }: React.InputHTMLAttributes<HTMLInputElement> & { label: string }) {
  return (
    <div>
      <label className="mb-1 block text-[11px] uppercase tracking-wider text-white/30">{label}</label>
      <input
        {...props}
        className="w-full rounded-md border border-white/6 bg-white/[0.03] px-3 py-2 text-sm text-white placeholder:text-white/20 focus:border-white/15 focus:outline-none focus:ring-1 focus:ring-white/10"
      />
    </div>
  );
}

export function Account() {
  const session = useAuthSession();
  const userId = session.userId || readSession().userId;
  const fileRef = useRef<HTMLInputElement>(null);
  const [tab, setTab] = useState<Tab>('profile');
  const [msg, setMsg] = useState<string | null>(null);
  const [busy, setBusy] = useState<string | null>(null);

  const { data: user, isLoading } = useQuery({
    queryKey: ['user', userId || 'me'],
    queryFn: () => userId ? api.get<User>(`/api/Users/${userId}`) : api.get<User>('/api/Users/Me'),
    enabled: true,
  });

  const effectiveUserId = userId || user?.Id || '';
  const { data: dp } = useDisplayPreferences(effectiveUserId || null, 'jellyflix-player', 'Jellyflix Web');

  const updProfile = useUpdateUserProfile(effectiveUserId || null);
  const updConfig = useUpdateUserConfiguration(effectiveUserId || null);
  const updDp = useUpdateDisplayPreferences(effectiveUserId || null, 'jellyflix-player', 'Jellyflix Web');
  const chgPw = useChangePassword(effectiveUserId || null);
  const upImg = useUploadUserImage(effectiveUserId || null);
  const rmImg = useDeleteUserImage(effectiveUserId || null);

  const [name, setName] = useState('');
  const [audioLang, setAudioLang] = useState('');
  const [subLang, setSubLang] = useState('');
  const [subMode, setSubMode] = useState('default');
  const [autoPlay, setAutoPlay] = useState(true);
  const [rememberAudio, setRememberAudio] = useState(true);
  const [rememberSub, setRememberSub] = useState(true);
  const [defaultAudio, setDefaultAudio] = useState(false);
  const [showCollections, setShowCollections] = useState(true);
  const [hidePlayed, setHidePlayed] = useState(false);
  const [skipIntro, setSkipIntro] = useState(false);
  const [skipPreview, setSkipPreview] = useState(false);
  const [skipOutro, setSkipOutro] = useState(false);
  const [showSkip, setShowSkip] = useState(true);
  const [curPw, setCurPw] = useState('');
  const [newPw, setNewPw] = useState('');
  const [confPw, setConfPw] = useState('');

  useEffect(() => {
    if (!user) return;
    setName(user.Name);
    setAudioLang(user.Configuration.AudioLanguagePreference || '');
    setSubLang(user.Configuration.SubtitleLanguagePreference || '');
    setSubMode(user.Configuration.SubtitleMode || 'default');
    setAutoPlay(user.Configuration.EnableNextEpisodeAutoPlay ?? true);
    setRememberAudio(user.Configuration.RememberAudioSelections ?? true);
    setRememberSub(user.Configuration.RememberSubtitleSelections ?? true);
    setDefaultAudio(user.Configuration.PlayDefaultAudioTrack ?? false);
    setShowCollections(user.Configuration.DisplayCollectionsView ?? true);
    setHidePlayed(user.Configuration.HidePlayedInLatest ?? false);
  }, [user]);

  useEffect(() => {
    if (!dp) return;
    const cp = { ...defaultPlayerCustomPrefs, ...(dp.CustomPrefs || {}) };
    setSkipIntro(parseBooleanPref(cp.autoSkipIntro, false));
    setSkipPreview(parseBooleanPref(cp.autoSkipPreview, false));
    setSkipOutro(parseBooleanPref(cp.autoSkipOutro, false));
    setShowSkip(parseBooleanPref(cp.showSkipOverlay, true));
  }, [dp]);

  const dpPayload = useMemo<DisplayPreferences | null>(() => {
    if (!dp) return null;
    return { ...dp, CustomPrefs: { ...dp.CustomPrefs, autoSkipIntro: String(skipIntro), autoSkipPreview: String(skipPreview), autoSkipOutro: String(skipOutro), showSkipOverlay: String(showSkip) } };
  }, [dp, skipIntro, skipPreview, skipOutro, showSkip]);

  const pending = !!busy || updProfile.isPending || updConfig.isPending || updDp.isPending || upImg.isPending || rmImg.isPending;

  if (isLoading || !user) return <div className="flex h-[60vh] items-center justify-center"><Loader2 className="h-6 w-6 animate-spin text-white/30" /></div>;

  const save = async (scope: string, fn: () => Promise<unknown>) => {
    if (pending) return;
    setMsg(null);
    setBusy(scope);
    try { await fn(); setMsg('Saved.'); } catch (e: unknown) { setMsg(e instanceof Error ? e.message : 'Unable to save changes.'); } finally { setBusy(null); }
  };

  const buildCfg = (): User['Configuration'] => ({
    ...user.Configuration,
    DisplayCollectionsView: showCollections,
    OrderedViews: user.Configuration.OrderedViews ?? [],
    GroupedFolders: user.Configuration.GroupedFolders ?? [],
    LatestItemsExcludes: user.Configuration.LatestItemsExcludes ?? [],
    MyMediaExcludes: user.Configuration.MyMediaExcludes ?? [],
    EnableNextEpisodeAutoPlay: autoPlay,
    RememberAudioSelections: rememberAudio,
    RememberSubtitleSelections: rememberSub,
    PlayDefaultAudioTrack: defaultAudio,
    AudioLanguagePreference: audioLang || undefined,
    SubtitleLanguagePreference: subLang || undefined,
    SubtitleMode: subMode,
    HidePlayedInLatest: hidePlayed,
  });

  return (
    <div className="mx-auto max-w-3xl px-4 py-8 md:px-8">
      {/* Header */}
      <div className="mb-6 flex items-center gap-3">
        <div className="flex h-10 w-10 items-center justify-center overflow-hidden rounded-lg bg-white/5">
          {user.PrimaryImageTag ? <img src={getUserImageUrl(user.Id, user.PrimaryImageTag, 80)} alt="" className="h-full w-full object-cover" /> : <UserIcon className="h-5 w-5 text-white/30" />}
        </div>
        <div>
          <h1 className="text-base font-medium text-white">{user.Name}</h1>
          <p className="text-xs text-white/30">Account settings</p>
        </div>
      </div>

      {/* Tabs */}
      <div className="mb-6 flex gap-1 border-b border-white/6">
        {tabs.map((t) => (
          <button key={t.id} onClick={() => setTab(t.id)} className={`rounded-t-md px-4 py-2 text-sm transition-colors ${tab === t.id ? 'bg-[#111113] text-white' : 'text-white/35 hover:text-white/60'}`}>{t.label}</button>
        ))}
      </div>

      {/* Message */}
      {msg && <div className="mb-4 flex items-center gap-2 rounded-md border border-white/6 bg-white/[0.02] px-3 py-2 text-xs text-white/60"><Check className="h-3.5 w-3.5 text-[#e50914]" />{msg}</div>}

      {/* Content */}
      <div className="rounded-lg border border-white/6 bg-[#111113] p-5">
        {tab === 'profile' && (
          <div className="space-y-4">
            <div className="flex items-start gap-5">
              <div className="flex flex-col items-center gap-2">
                <div className="flex h-16 w-16 items-center justify-center overflow-hidden rounded-lg bg-white/5">
                  {user.PrimaryImageTag ? <img src={getUserImageUrl(user.Id, user.PrimaryImageTag, 128)} alt="" className="h-full w-full object-cover" /> : <UserIcon className="h-7 w-7 text-white/20" />}
                </div>
                <div className="flex gap-1.5">
                  <button onClick={() => fileRef.current?.click()} disabled={pending} className="inline-flex items-center gap-1 rounded-md border border-white/6 bg-white/[0.03] px-2.5 py-1 text-[11px] text-white/50 hover:bg-white/[0.06] disabled:opacity-30"><Camera className="h-3 w-3" />Photo</button>
                  <button onClick={async () => { if (!user.PrimaryImageTag || pending) return; await save('img', async () => { const u = await rmImg.mutateAsync(); localStorage.setItem('jellyflix_user', JSON.stringify(u)); }); }} disabled={!user.PrimaryImageTag || pending} className="inline-flex items-center gap-1 rounded-md border border-white/6 bg-white/[0.03] px-2.5 py-1 text-[11px] text-white/35 hover:bg-white/[0.06] disabled:opacity-30"><ImageMinus className="h-3 w-3" />Remove</button>
                </div>
                <input ref={fileRef} type="file" accept="image/*" className="hidden" onChange={async (e: ChangeEvent<HTMLInputElement>) => { const f = e.target.files?.[0]; if (!f || pending) return; await save('img', async () => { const u = await upImg.mutateAsync(f); localStorage.setItem('jellyflix_user', JSON.stringify(u)); }); e.target.value = ''; }} />
              </div>
              <div className="flex-1 space-y-3">
                <Input label="Name" value={name} onChange={(e) => setName(e.target.value)} />
                <button onClick={() => save('profile', async () => { const u = await updProfile.mutateAsync({ name }); localStorage.setItem('jellyflix_user', JSON.stringify(u)); })} disabled={pending} className="inline-flex items-center gap-1.5 rounded-md bg-[#e50914] px-3.5 py-1.5 text-xs font-medium text-white hover:bg-[#f40612] disabled:opacity-30"><Save className="h-3 w-3" />Save</button>
              </div>
            </div>
          </div>
        )}

        {tab === 'password' && (
          <form onSubmit={async (e: FormEvent) => { e.preventDefault(); if (pending) return; setMsg(null); if (!newPw.trim()) { setMsg('Enter the new password.'); return; } if (user.HasPassword && !curPw.trim()) { setMsg('Enter the current password.'); return; } if (newPw !== confPw) { setMsg('Password confirmation does not match.'); return; } await save('pw', async () => { await chgPw.mutateAsync({ currentPassword: curPw || undefined, newPassword: newPw }); setCurPw(''); setNewPw(''); setConfPw(''); }); }} className="space-y-3">
            <div className="grid gap-3 md:grid-cols-3">
              <Input label="Current password" type="password" value={curPw} onChange={(e) => setCurPw(e.target.value)} autoComplete="current-password" />
              <Input label="New password" type="password" value={newPw} onChange={(e) => setNewPw(e.target.value)} autoComplete="new-password" />
              <Input label="Confirm" type="password" value={confPw} onChange={(e) => setConfPw(e.target.value)} autoComplete="new-password" />
            </div>
            <button type="submit" disabled={chgPw.isPending} className="inline-flex items-center gap-1.5 rounded-md bg-white px-3.5 py-1.5 text-xs font-medium text-black hover:bg-white/90 disabled:opacity-30"><KeyRound className="h-3 w-3" />Update password</button>
          </form>
        )}

        {tab === 'playback' && (
          <div className="space-y-4">
            <div className="grid gap-1 md:grid-cols-2">
              <Toggle label="Autoplay next episode" checked={autoPlay} onChange={setAutoPlay} />
              <Toggle label="Remember audio track" checked={rememberAudio} onChange={setRememberAudio} />
              <Toggle label="Remember subtitle track" checked={rememberSub} onChange={setRememberSub} />
              <Toggle label="Use media default audio" checked={defaultAudio} onChange={setDefaultAudio} />
              <Toggle label="Show collections" checked={showCollections} onChange={setShowCollections} />
              <Toggle label="Hide watched items from recents" checked={hidePlayed} onChange={setHidePlayed} />
            </div>
            <div className="grid gap-3 md:grid-cols-3">
              <Input label="Audio language" value={audioLang} onChange={(e) => setAudioLang(e.target.value)} placeholder="pt-BR, ja, en..." />
              <Input label="Subtitle language" value={subLang} onChange={(e) => setSubLang(e.target.value)} placeholder="pt-BR, en..." />
              <div>
                <label className="mb-1 block text-[11px] uppercase tracking-wider text-white/30">Subtitle mode</label>
                <select value={subMode} onChange={(e) => setSubMode(e.target.value)} className="w-full rounded-md border border-white/6 bg-white/[0.03] px-3 py-2 text-sm text-white focus:border-white/15 focus:outline-none">
                  <option value="default">Default</option>
                  <option value="always">Always</option>
                  <option value="onlyforced">Forced only</option>
                  <option value="none">Disabled</option>
                  <option value="smart">Smart</option>
                </select>
              </div>
            </div>
            <button onClick={() => save('playback', async () => { await updConfig.mutateAsync(buildCfg()); })} disabled={pending} className="inline-flex items-center gap-1.5 rounded-md bg-[#e50914] px-3.5 py-1.5 text-xs font-medium text-white hover:bg-[#f40612] disabled:opacity-30"><Save className="h-3 w-3" />Save</button>
          </div>
        )}

        {tab === 'player' && (
          <div className="space-y-4">
            <div className="grid gap-1 md:grid-cols-2">
              <Toggle label="Skip intro" checked={skipIntro} onChange={setSkipIntro} />
              <Toggle label="Skip preview recap" checked={skipPreview} onChange={setSkipPreview} />
              <Toggle label="Skip credits" checked={skipOutro} onChange={setSkipOutro} />
              <Toggle label="Show skip button" checked={showSkip} onChange={setShowSkip} />
            </div>
            <button onClick={() => save('player', async () => { if (!dpPayload) return; await updDp.mutateAsync(dpPayload); })} disabled={!dpPayload || pending} className="inline-flex items-center gap-1.5 rounded-md bg-white px-3.5 py-1.5 text-xs font-medium text-black hover:bg-white/90 disabled:opacity-30"><Save className="h-3 w-3" />Save</button>
          </div>
        )}
      </div>
    </div>
  );
}
