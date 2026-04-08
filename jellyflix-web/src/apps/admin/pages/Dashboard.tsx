import { useMemo } from 'react';
import { useIngestionJobs, useIngestionSummary } from '@/lib/api/hooks';
import { useQuery } from '@tanstack/react-query';
import { api } from '@/lib/api/client';
import type { IngestionJob } from '@/lib/api/types';
import { CheckCircle, Clock, XCircle, BarChart3, LoaderCircle, PlayCircle, Users, HardDrive, Activity, AlertTriangle } from 'lucide-react';

interface ServerInfo {
  version: string;
  uptime: string;
  memoryUsageMB: number;
  activeStreams: number;
}

function isSkippedJob(job: IngestionJob) {
  const status = job.Status.trim().toLowerCase();
  const failure = (job.FailureReason ?? '').trim().toLowerCase();
  return status === 'skipped' || failure.startsWith('skipped') || failure.includes(' skipped ');
}

function compactFailureReason(reason?: string) {
  if (!reason) {
    return '';
  }
  const compact = reason.split('\n')[0]?.replace(/\s+/g, ' ').trim() ?? '';
  if (compact.length <= 88) {
    return compact;
  }
  return `${compact.slice(0, 85)}...`;
}

function StatCard({
  label,
  value,
  icon: Icon,
  color,
  loading,
}: {
  label: string;
  value: string;
  icon: typeof PlayCircle;
  color: string;
  loading?: boolean;
}) {
  return (
    <div className="bg-netflix-dark rounded-lg p-5 border border-white/10">
      <div className="flex items-center justify-between mb-3">
        <Icon className={`w-5 h-5 ${color}`} />
        {loading && <LoaderCircle className="w-4 h-4 animate-spin text-white/40" />}
      </div>
      <p className="text-xl font-bold">{value}</p>
      <p className="text-xs text-white/50 mt-1">{label}</p>
    </div>
  );
}

export function Dashboard() {
  const { data: ingestion, isLoading: ingestionLoading } = useIngestionSummary();
  const { data: jobs, isLoading: jobsLoading } = useIngestionJobs();
  const { data: users, isLoading: usersLoading } = useQuery({
    queryKey: ['admin', 'users'],
    queryFn: () => api.get<{ Id: string; Name: string; Policy: { IsAdministrator: boolean } }[]>('/api/Users'),
  });
  const { data: serverInfo } = useQuery<ServerInfo>({
    queryKey: ['admin', 'server-info'],
    queryFn: () => api.get<ServerInfo>('/api/System/Info'),
    staleTime: 30000,
  });

  const adminCount = users?.filter((u) => u.Policy.IsAdministrator).length ?? 0;
  const userCount = users?.length ?? 0;
  const recentFailures = useMemo(
    () => (jobs?.Items ?? []).filter((job) => job.Status === 'Failed' && !isSkippedJob(job)).slice(0, 5),
    [jobs?.Items],
  );

  const completionRate = ingestion && ingestion.Total > 0
    ? Math.round((ingestion.Completed / ingestion.Total) * 100)
    : 0;

  return (
    <div className="animate-fade-in">
      <h1 className="text-2xl font-bold mb-8">Dashboard</h1>

      {/* Stats */}
      <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-4 mb-8">
        <StatCard
          label="Total users"
          value={usersLoading ? '...' : String(userCount)}
          icon={Users}
          color="text-blue-500"
          loading={usersLoading}
        />
        <StatCard
          label="Administradores"
          value={usersLoading ? '...' : String(adminCount)}
          icon={Activity}
          color="text-yellow-500"
          loading={usersLoading}
        />
        <StatCard
          label="Streams ativos"
          value={serverInfo ? String(serverInfo.activeStreams) : 'N/D'}
          icon={PlayCircle}
          color="text-green-500"
        />
        <StatCard
          label="Taxa de conclusao"
          value={ingestionLoading ? '...' : `${completionRate}%`}
          icon={HardDrive}
          color="text-purple-500"
          loading={ingestionLoading}
        />
      </div>

      {/* Ingestion status */}
      <div className="grid grid-cols-1 lg:grid-cols-2 gap-6 mb-8">
        <div className="bg-netflix-dark rounded-lg p-6 border border-white/10">
          <h2 className="text-lg font-semibold mb-4">Ingestion Status</h2>
          {ingestionLoading ? (
            <div className="flex justify-center py-8">
              <LoaderCircle className="w-6 h-6 animate-spin text-netflix-red" />
            </div>
          ) : (
            <div className="space-y-3">
              <div className="flex items-center justify-between">
                <span className="flex items-center gap-2 text-sm">
                  <CheckCircle className="w-4 h-4 text-green-500" />
                  Completed
                </span>
                <span className="font-mono text-green-400">{ingestion?.Completed ?? 0}</span>
              </div>
              <div className="flex items-center justify-between">
                <span className="flex items-center gap-2 text-sm">
                  <Clock className="w-4 h-4 text-yellow-500" />
                  Running
                </span>
                <span className="font-mono text-yellow-400">{ingestion?.Running ?? 0}</span>
              </div>
              <div className="flex items-center justify-between">
                <span className="flex items-center gap-2 text-sm">
                  <XCircle className="w-4 h-4 text-red-500" />
                  Failed
                </span>
                <span className="font-mono text-red-400">{ingestion?.Failed ?? 0}</span>
              </div>
              <div className="flex items-center justify-between pt-3 border-t border-white/10">
                <span className="font-semibold">Total processed</span>
                <span className="font-mono">{ingestion?.Total ?? 0}</span>
              </div>

              {/* Progress bar */}
              {ingestion && ingestion.Total > 0 && (
                <div className="mt-4">
                  <div className="h-2 rounded-full bg-white/10 overflow-hidden">
                    <div
                      className="h-full bg-green-500 transition-all duration-500"
                      style={{ width: `${completionRate}%` }}
                    />
                  </div>
                  <p className="text-xs text-white/40 mt-2 text-right">{completionRate}% completed</p>
                </div>
              )}
            </div>
          )}
        </div>

        {/* Recent failures */}
        <div className="bg-netflix-dark rounded-lg p-6 border border-white/10">
          <h2 className="text-lg font-semibold mb-4">Recent failures</h2>
          {jobsLoading ? (
            <div className="flex justify-center py-8">
              <LoaderCircle className="w-6 h-6 animate-spin text-netflix-red" />
            </div>
          ) : recentFailures.length > 0 ? (
            <div className="space-y-2">
              {recentFailures.map((job) => (
                <div key={job.JobId} className="flex items-start gap-3 rounded-lg border border-red-500/10 bg-red-500/5 p-3">
                  <AlertTriangle className="w-4 h-4 text-red-400 mt-0.5 flex-none" />
                  <div className="min-w-0 flex-1">
                    <p className="text-sm font-medium text-white truncate">
                      {job.DetectedTitle || job.MatchedTitle || 'Unknown title'}
                    </p>
                    {job.FailureReason && (
                      <p className="text-xs text-red-300/60 mt-0.5 truncate">{compactFailureReason(job.FailureReason)}</p>
                    )}
                  </div>
                </div>
              ))}
            </div>
          ) : (
            <div className="flex flex-col items-center justify-center py-8 text-center">
              <CheckCircle className="w-8 h-8 text-green-500 mb-2" />
              <p className="text-sm text-white/50">No recent failures</p>
            </div>
          )}
        </div>
      </div>

      {/* Server info */}
      <div className="bg-netflix-dark rounded-lg p-6 border border-white/10">
        <h2 className="text-lg font-semibold mb-4">Server information</h2>
        <div className="grid grid-cols-2 md:grid-cols-4 gap-4 text-sm">
          <div>
            <p className="text-white/40 text-xs">Version</p>
            <p className="font-mono mt-1">{serverInfo?.version ?? '10.12.0'}</p>
          </div>
          <div>
            <p className="text-white/40 text-xs">Uptime</p>
            <p className="font-mono mt-1">{serverInfo?.uptime ?? 'N/D'}</p>
          </div>
          <div>
            <p className="text-white/40 text-xs">Memory</p>
            <p className="font-mono mt-1">
              {serverInfo ? `${Math.round(serverInfo.memoryUsageMB)} MB` : '~45 MB'}
            </p>
          </div>
          <div>
            <p className="text-white/40 text-xs">Database</p>
            <p className="font-mono mt-1">SQLite (WAL)</p>
          </div>
        </div>
      </div>

      {/* Placeholder for activity chart */}
      <div className="mt-6 bg-netflix-dark rounded-lg p-6 border border-white/10">
        <div className="flex items-center gap-2 mb-2">
          <BarChart3 className="w-5 h-5 text-white/40" />
          <h2 className="text-lg font-semibold">Atividade de Streams (24h)</h2>
        </div>
        <p className="text-sm text-white/40">
          Metricas de atividade em tempo real serao disponiveis quando o endpoint de monitoramento for implementado no backend.
        </p>
      </div>
    </div>
  );
}
