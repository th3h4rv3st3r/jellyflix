import { useCallback, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '@/lib/api/client';
import { useChangePassword, useCreateUser, useDeleteUser, useUpdateUserConfiguration, useUpdateUserProfile } from '@/lib/api/hooks';
import type { User } from '@/lib/api/types';
import { Search, Shield, User as UserIcon, Trash2, Edit, X, Save, KeyRound, AlertTriangle, Plus } from 'lucide-react';
import { getUserImageUrl } from '@/lib/utils/image';

function UserEditor({
  user,
  onClose,
  onUserListRefresh,
}: {
  user: User;
  onClose: () => void;
  onUserListRefresh: () => void;
}) {
  const updateProfile = useUpdateUserProfile(user.Id);
  const updateConfiguration = useUpdateUserConfiguration(user.Id);
  const changePassword = useChangePassword(user.Id);
  const deleteUser = useDeleteUser();

  const [name, setName] = useState(user.Name);
  const [enableNextEpisodeAutoPlay, setEnableNextEpisodeAutoPlay] = useState(user.Configuration.EnableNextEpisodeAutoPlay);
  const [rememberAudioSelections, setRememberAudioSelections] = useState(user.Configuration.RememberAudioSelections ?? true);
  const [rememberSubtitleSelections, setRememberSubtitleSelections] = useState(user.Configuration.RememberSubtitleSelections ?? true);
  const [playDefaultAudioTrack, setPlayDefaultAudioTrack] = useState(user.Configuration.PlayDefaultAudioTrack ?? false);
  const [newPassword, setNewPassword] = useState('');
  const [message, setMessage] = useState<string | null>(null);
  const [deleteConfirm, setDeleteConfirm] = useState('');

  const saveChanges = async () => {
    setMessage(null);
    try {
      await updateProfile.mutateAsync({ name });
      await updateConfiguration.mutateAsync({
        ...user.Configuration,
        DisplayCollectionsView: user.Configuration.DisplayCollectionsView,
        OrderedViews: user.Configuration.OrderedViews ?? [],
        GroupedFolders: user.Configuration.GroupedFolders ?? [],
        LatestItemsExcludes: user.Configuration.LatestItemsExcludes ?? [],
        MyMediaExcludes: user.Configuration.MyMediaExcludes ?? [],
        EnableNextEpisodeAutoPlay: enableNextEpisodeAutoPlay,
        RememberAudioSelections: rememberAudioSelections,
        RememberSubtitleSelections: rememberSubtitleSelections,
        PlayDefaultAudioTrack: playDefaultAudioTrack,
      });

      if (newPassword.trim()) {
        await changePassword.mutateAsync({ newPassword: newPassword.trim() });
        setNewPassword('');
      }

      setMessage('User updated.');
      onUserListRefresh();
    } catch (error) {
      setMessage(error instanceof Error ? error.message : 'Unable to update user.');
    }
  };

  const removeUser = async () => {
    if (deleteConfirm.trim() !== user.Name) {
      setMessage('Confirme digitando o nome completo do usuario.');
      return;
    }

    setMessage(null);
    try {
      await deleteUser.mutateAsync(user.Id);
      onUserListRefresh();
      onClose();
    } catch (error) {
      setMessage(error instanceof Error ? error.message : 'Unable to remove user.');
    }
  };

  return (
    <div className="fixed inset-0 z-[120] flex items-center justify-center bg-black/80 p-4 backdrop-blur-sm" onClick={onClose}>
      <div
        className="w-full max-w-3xl rounded-[2rem] border border-white/10 bg-netflix-dark p-6 shadow-2xl"
        onClick={(event) => event.stopPropagation()}
      >
        <div className="mb-6 flex items-start justify-between gap-4">
          <div className="flex items-center gap-4">
            <div className="flex h-14 w-14 items-center justify-center overflow-hidden rounded-2xl bg-white/8">
              {user.PrimaryImageTag ? (
                <img
                  src={getUserImageUrl(user.Id, user.PrimaryImageTag, 128)}
                  alt={user.Name}
                  className="h-full w-full object-cover"
                />
              ) : (
                <UserIcon className="h-6 w-6 text-white/70" />
              )}
            </div>
            <div>
              <p className="text-[11px] uppercase tracking-[0.22em] text-white/42">Edit user</p>
              <h2 className="mt-1 text-2xl font-semibold text-white">{user.Name}</h2>
            </div>
          </div>

          <button
            type="button"
            onClick={onClose}
            className="rounded-full p-2 transition-colors hover:bg-white/10"
          >
            <X className="h-5 w-5" />
          </button>
        </div>

        <div className="grid gap-6 lg:grid-cols-[1fr_0.9fr]">
          <div className="space-y-4">
            <div>
              <label htmlFor="admin-user-name" className="mb-2 block text-sm text-white/65">
                User name
              </label>
              <input
                id="admin-user-name"
                type="text"
                value={name}
                onChange={(event) => setName(event.target.value)}
                className="w-full rounded-2xl border border-white/12 bg-black/20 px-4 py-3 text-white focus:border-netflix-red focus:outline-none"
              />
            </div>

            <div>
              <label htmlFor="admin-user-password" className="mb-2 block text-sm text-white/65">
                Set a new password
              </label>
              <input
                id="admin-user-password"
                type="password"
                value={newPassword}
                onChange={(event) => setNewPassword(event.target.value)}
                className="w-full rounded-2xl border border-white/12 bg-black/20 px-4 py-3 text-white focus:border-netflix-red focus:outline-none"
                placeholder="Opcional"
              />
            </div>
          </div>

          <div className="space-y-3 rounded-[1.6rem] border border-white/8 bg-white/[0.03] p-4">
            <label className="flex items-center justify-between gap-4 rounded-2xl bg-black/20 px-4 py-3">
              <div>
                <p className="font-medium text-white">Autoplay next episode</p>
                <p className="text-sm text-white/55">Use the player countdown automatically.</p>
              </div>
              <input
                type="checkbox"
                checked={enableNextEpisodeAutoPlay}
                onChange={(event) => setEnableNextEpisodeAutoPlay(event.target.checked)}
                className="h-5 w-5 accent-netflix-red"
              />
            </label>

            <label className="flex items-center justify-between gap-4 rounded-2xl bg-black/20 px-4 py-3">
              <div>
                <p className="font-medium text-white">Remember audio</p>
                <p className="text-sm text-white/55">Keep the last selected audio track.</p>
              </div>
              <input
                type="checkbox"
                checked={rememberAudioSelections}
                onChange={(event) => setRememberAudioSelections(event.target.checked)}
                className="h-5 w-5 accent-netflix-red"
              />
            </label>

            <label className="flex items-center justify-between gap-4 rounded-2xl bg-black/20 px-4 py-3">
              <div>
                <p className="font-medium text-white">Remember subtitles</p>
                <p className="text-sm text-white/55">Keep the last selected subtitle track.</p>
              </div>
              <input
                type="checkbox"
                checked={rememberSubtitleSelections}
                onChange={(event) => setRememberSubtitleSelections(event.target.checked)}
                className="h-5 w-5 accent-netflix-red"
              />
            </label>

            <label className="flex items-center justify-between gap-4 rounded-2xl bg-black/20 px-4 py-3">
              <div>
                <p className="font-medium text-white">Use media default audio</p>
                <p className="text-sm text-white/55">Ignore saved track memory when enabled.</p>
              </div>
              <input
                type="checkbox"
                checked={playDefaultAudioTrack}
                onChange={(event) => setPlayDefaultAudioTrack(event.target.checked)}
                className="h-5 w-5 accent-netflix-red"
              />
            </label>
          </div>
        </div>

        <div className="mt-6 flex flex-wrap items-center gap-3">
          <button
            type="button"
            onClick={saveChanges}
            disabled={updateProfile.isPending || updateConfiguration.isPending || changePassword.isPending}
            className="inline-flex items-center gap-2 rounded-full bg-netflix-red px-5 py-3 font-semibold text-white transition-colors hover:bg-netflix-red-hover disabled:cursor-not-allowed disabled:opacity-55"
          >
            <Save className="h-4 w-4" />
            Save
          </button>
          <button
            type="button"
            onClick={() => setNewPassword('')}
            className="inline-flex items-center gap-2 rounded-full border border-white/14 bg-white/[0.04] px-5 py-3 font-medium text-white/82 transition-colors hover:bg-white/[0.08]"
          >
            <KeyRound className="h-4 w-4" />
            Limpar senha temporaria
          </button>
          {message && <span className="text-sm text-white/72">{message}</span>}
        </div>

        <div className="mt-8 rounded-[1.6rem] border border-red-500/20 bg-red-500/10 p-4">
          <p className="text-sm font-semibold text-red-200">Delete zone</p>
          <p className="mt-2 text-sm leading-6 text-red-100/75">
            To permanently remove this account, type <strong>{user.Name}</strong> and confirm. The backend prevents deletion of the last administrator.
          </p>
          <div className="mt-3 flex flex-col gap-3 md:flex-row">
            <input
              type="text"
              value={deleteConfirm}
              onChange={(event) => setDeleteConfirm(event.target.value)}
              className="flex-1 rounded-2xl border border-red-300/20 bg-black/20 px-4 py-3 text-white focus:border-red-300/45 focus:outline-none"
              placeholder={`Type ${user.Name}`}
            />
            <button
              type="button"
              onClick={removeUser}
              disabled={deleteUser.isPending}
              className="inline-flex items-center justify-center gap-2 rounded-full bg-red-500 px-5 py-3 font-semibold text-white transition-colors hover:bg-red-400 disabled:cursor-not-allowed disabled:opacity-55"
            >
              <Trash2 className="h-4 w-4" />
              Delete user
            </button>
          </div>
        </div>
      </div>
    </div>
  );
}

function CreateUserDialog({
  onClose,
  onUserListRefresh,
}: {
  onClose: () => void;
  onUserListRefresh: () => void;
}) {
  const createUser = useCreateUser();
  const [name, setName] = useState('');
  const [password, setPassword] = useState('');
  const [isAdministrator, setIsAdministrator] = useState(false);
  const [message, setMessage] = useState<string | null>(null);

  const handleCreate = async () => {
    setMessage(null);
    if (!name.trim()) {
      setMessage('Enter the user name.');
      return;
    }
    if (!password.trim()) {
      setMessage('Enter an initial password.');
      return;
    }

    try {
      await createUser.mutateAsync({
        name: name.trim(),
        password: password.trim(),
        isAdministrator,
      });
      onUserListRefresh();
      onClose();
    } catch (error) {
      setMessage(error instanceof Error ? error.message : 'Unable to create user.');
    }
  };

  return (
    <div className="fixed inset-0 z-[120] flex items-center justify-center bg-black/80 p-4 backdrop-blur-sm" onClick={onClose}>
      <div
        className="w-full max-w-xl rounded-[2rem] border border-white/10 bg-netflix-dark p-6 shadow-2xl"
        onClick={(event) => event.stopPropagation()}
      >
        <div className="mb-6 flex items-start justify-between gap-4">
          <div>
            <p className="text-[11px] uppercase tracking-[0.22em] text-white/42">Novo usuário</p>
            <h2 className="mt-1 text-2xl font-semibold text-white">Criar conta manualmente</h2>
          </div>
          <button type="button" onClick={onClose} className="rounded-full p-2 transition-colors hover:bg-white/10">
            <X className="h-5 w-5" />
          </button>
        </div>

        <div className="space-y-4">
          <div>
            <label htmlFor="create-user-name" className="mb-2 block text-sm text-white/65">User name</label>
            <input
              id="create-user-name"
              type="text"
              value={name}
              onChange={(event) => setName(event.target.value)}
              className="w-full rounded-2xl border border-white/12 bg-black/20 px-4 py-3 text-white focus:border-netflix-red focus:outline-none"
            />
          </div>

          <div>
            <label htmlFor="create-user-password" className="mb-2 block text-sm text-white/65">Initial password</label>
            <input
              id="create-user-password"
              type="password"
              value={password}
              onChange={(event) => setPassword(event.target.value)}
              className="w-full rounded-2xl border border-white/12 bg-black/20 px-4 py-3 text-white focus:border-netflix-red focus:outline-none"
            />
          </div>

          <label className="flex items-center justify-between gap-4 rounded-2xl border border-white/8 bg-white/[0.03] px-4 py-3">
            <div>
              <p className="font-medium text-white">Administrator</p>
              <p className="text-sm text-white/55">Grants access to the admin panel and user management.</p>
            </div>
            <input
              type="checkbox"
              checked={isAdministrator}
              onChange={(event) => setIsAdministrator(event.target.checked)}
              className="h-5 w-5 accent-netflix-red"
            />
          </label>
        </div>

        <div className="mt-6 flex flex-wrap items-center gap-3">
          <button
            type="button"
            onClick={handleCreate}
            disabled={createUser.isPending}
            className="inline-flex items-center gap-2 rounded-full bg-netflix-red px-5 py-3 font-semibold text-white transition-colors hover:bg-netflix-red-hover disabled:cursor-not-allowed disabled:opacity-55"
          >
            <Plus className="h-4 w-4" />
            Create user
          </button>
          {message && <span className="text-sm text-white/72">{message}</span>}
        </div>
      </div>
    </div>
  );
}

export function Users() {
  const queryClient = useQueryClient();
  const [search, setSearch] = useState('');
  const [selectedUser, setSelectedUser] = useState<User | null>(null);
  const [createDialogOpen, setCreateDialogOpen] = useState(false);
  const [deleteTarget, setDeleteTarget] = useState<User | null>(null);
  const [brokenImageIds, setBrokenImageIds] = useState<Record<string, boolean>>({});
  const deleteUser = useDeleteUser();

  const { data: users, isLoading } = useQuery({
    queryKey: ['admin', 'users'],
    queryFn: () => api.get<User[]>('/api/Users'),
  });

  const refreshUserList = useCallback(() => {
    void queryClient.invalidateQueries({ queryKey: ['admin', 'users'] });
  }, [queryClient]);

  const handleDeleteUser = useCallback(async () => {
    if (!deleteTarget) {
      return;
    }
    try {
      await deleteUser.mutateAsync(deleteTarget.Id);
      setDeleteTarget(null);
      refreshUserList();
    } catch (error) {
      // Error handled by mutation
    }
  }, [deleteTarget, deleteUser, refreshUserList]);

  const filtered = users?.filter((user) => user.Name.toLowerCase().includes(search.toLowerCase()));

  return (
    <div className="animate-fade-in">
      <div className="mb-8 flex items-center justify-between gap-4">
        <h1 className="text-2xl font-bold">Users</h1>
        <div className="flex items-center gap-3">
          <button
            type="button"
            onClick={() => setCreateDialogOpen(true)}
            className="inline-flex items-center gap-2 rounded-full bg-netflix-red px-4 py-2 text-sm font-semibold text-white transition-colors hover:bg-netflix-red-hover"
          >
            <Plus className="h-4 w-4" />
            Add user
          </button>
          <div className="relative">
            <Search className="absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-white/40" />
            <input
              type="text"
              value={search}
              onChange={(event) => setSearch(event.target.value)}
              placeholder="Search users..."
              className="w-64 rounded border border-white/20 bg-white/10 py-2 pl-10 pr-4 text-sm text-white placeholder-white/40 focus:border-netflix-red focus:outline-none"
            />
          </div>
        </div>
      </div>

      {isLoading ? (
        <div className="flex justify-center py-20">
          <div className="h-8 w-8 animate-spin rounded-full border-2 border-netflix-red border-t-transparent" />
        </div>
      ) : (
        <div className="overflow-hidden rounded-lg border border-white/10 bg-netflix-dark">
          <table className="w-full">
            <thead>
              <tr className="border-b border-white/10">
                <th className="px-6 py-3 text-left text-sm font-medium text-white/50">User</th>
                <th className="px-6 py-3 text-left text-sm font-medium text-white/50">Tipo</th>
                <th className="px-6 py-3 text-left text-sm font-medium text-white/50">Preferências</th>
                <th className="px-6 py-3 text-right text-sm font-medium text-white/50">Ações</th>
              </tr>
            </thead>
            <tbody>
              {filtered?.map((user) => (
                <tr key={user.Id} className="border-b border-white/5 transition-colors hover:bg-white/5">
                  <td className="px-6 py-4">
                    <div className="flex items-center gap-3">
                      <div className="flex h-9 w-9 items-center justify-center overflow-hidden rounded-full bg-netflix-red/20">
                        {user.PrimaryImageTag && !brokenImageIds[user.Id] ? (
                          <img
                            src={getUserImageUrl(user.Id, user.PrimaryImageTag, 64)}
                            alt={user.Name}
                            className="h-full w-full rounded-full object-cover"
                            loading="lazy"
                            onError={() => {
                              setBrokenImageIds((current) => ({ ...current, [user.Id]: true }));
                            }}
                          />
                        ) : (
                          <UserIcon className="h-4 w-4 text-netflix-red" />
                        )}
                      </div>
                      <div>
                        <p className="font-medium text-white">{user.Name}</p>
                        <p className="text-xs text-white/45">{user.Id}</p>
                      </div>
                    </div>
                  </td>
                  <td className="px-6 py-4">
                    {user.Policy.IsAdministrator ? (
                      <span className="flex w-fit items-center gap-1 rounded-full bg-netflix-red/20 px-2 py-1 text-xs text-netflix-red">
                        <Shield className="h-3 w-3" />
                        Admin
                      </span>
                    ) : (
                      <span className="text-sm text-white/50">User</span>
                    )}
                  </td>
                  <td className="px-6 py-4 text-sm text-white/50">
                    {user.Configuration.EnableNextEpisodeAutoPlay ? 'Autoplay enabled' : 'Autoplay disabled'}
                  </td>
                  <td className="px-6 py-4 text-right">
                    <div className="flex items-center justify-end gap-2">
                      <button
                        type="button"
                        onClick={() => setSelectedUser(user)}
                        className="rounded p-2 transition-colors hover:bg-white/10"
                        title="Edit user"
                      >
                        <Edit className="h-4 w-4 text-white/70" />
                      </button>
                      <button
                        type="button"
                        onClick={() => setDeleteTarget(user)}
                        className="rounded p-2 transition-colors hover:bg-white/10"
                        title="Delete user"
                      >
                        <Trash2 className="h-4 w-4 text-red-400" />
                      </button>
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      {selectedUser && <UserEditor key={selectedUser.Id} user={selectedUser} onClose={() => setSelectedUser(null)} onUserListRefresh={refreshUserList} />}
      {createDialogOpen && <CreateUserDialog onClose={() => setCreateDialogOpen(false)} onUserListRefresh={refreshUserList} />}

      {/* Delete confirmation dialog */}
      {deleteTarget && (
        <div className="fixed inset-0 z-[120] flex items-center justify-center bg-black/80 p-4 backdrop-blur-sm" onClick={() => setDeleteTarget(null)}>
          <div
            className="w-full max-w-md rounded-[2rem] border border-red-500/20 bg-netflix-dark p-6 shadow-2xl"
            onClick={(event) => event.stopPropagation()}
          >
            <div className="flex items-center gap-3 mb-4">
              <div className="flex h-12 w-12 items-center justify-center rounded-full bg-red-500/15">
                <AlertTriangle className="h-6 w-6 text-red-400" />
              </div>
              <div>
                <p className="text-lg font-semibold text-white">Delete user</p>
                <p className="text-sm text-white/55">Acao irreversivel</p>
              </div>
            </div>
            <p className="text-sm text-white/70 mb-6">
              Tem certeza que deseja excluir <strong className="text-white">{deleteTarget.Name}</strong>?
              O backend impede a exclusao do ultimo administrador.
            </p>
            <div className="flex justify-end gap-3">
              <button
                type="button"
                onClick={() => setDeleteTarget(null)}
                className="rounded-xl border border-white/14 bg-white/[0.04] px-5 py-2.5 text-sm font-medium text-white/82 transition-colors hover:bg-white/[0.08]"
              >
                Cancelar
              </button>
              <button
                type="button"
                onClick={handleDeleteUser}
                disabled={deleteUser.isPending}
                className="inline-flex items-center gap-2 rounded-xl bg-red-500 px-5 py-2.5 text-sm font-semibold text-white transition-colors hover:bg-red-400 disabled:cursor-not-allowed disabled:opacity-55"
              >
                <Trash2 className="h-4 w-4" />
                Delete
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
