import { useMemo } from 'react';
import { useIngestionJobs, useIngestionSummary } from '@/lib/api/hooks';
import type { IngestionJob } from '@/lib/api/types';
import { CheckCircle, XCircle, Clock, AlertTriangle, RefreshCw } from 'lucide-react';

const statusIcons: Record<string, typeof Clock> = {
  Completed: CheckCircle,
  Failed: XCircle,
  Processing: RefreshCw,
  Pending: Clock,
};

const statusColors: Record<string, string> = {
  Completed: 'text-green-500',
  Failed: 'text-red-500',
  Processing: 'text-yellow-500',
  Pending: 'text-blue-500',
};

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
  if (compact.length <= 96) {
    return compact;
  }
  return `${compact.slice(0, 93)}...`;
}

export function Ingestion() {
  const { data: summary } = useIngestionSummary();
  const { data: jobs, isLoading } = useIngestionJobs();
  const visibleJobs = useMemo(
    () => (jobs?.Items ?? []).filter((job) => !isSkippedJob(job)).slice(0, 50),
    [jobs?.Items],
  );

  return (
    <div className="animate-fade-in">
      <h1 className="text-2xl font-bold mb-8">Media Ingestion</h1>

      {/* Summary cards */}
      <div className="grid grid-cols-2 md:grid-cols-4 gap-4 mb-8">
        <div className="bg-netflix-dark rounded-lg p-4 border border-white/10">
          <p className="text-2xl font-bold">{summary?.Total || 0}</p>
          <p className="text-sm text-white/50">Total</p>
        </div>
        <div className="bg-netflix-dark rounded-lg p-4 border border-white/10">
          <p className="text-2xl font-bold text-green-500">{summary?.Completed || 0}</p>
          <p className="text-sm text-white/50">Completados</p>
        </div>
        <div className="bg-netflix-dark rounded-lg p-4 border border-white/10">
          <p className="text-2xl font-bold text-yellow-500">{summary?.Running || 0}</p>
          <p className="text-sm text-white/50">Pendentes</p>
        </div>
        <div className="bg-netflix-dark rounded-lg p-4 border border-white/10">
          <p className="text-2xl font-bold text-red-500">{summary?.Failed || 0}</p>
          <p className="text-sm text-white/50">Falhas</p>
        </div>
      </div>

      {/* Jobs table */}
      <div className="bg-netflix-dark rounded-lg border border-white/10 overflow-hidden">
        <div className="px-6 py-4 border-b border-white/10">
          <h2 className="font-semibold">Jobs Recentes</h2>
        </div>

        {isLoading ? (
          <div className="flex justify-center py-12">
            <div className="w-6 h-6 border-2 border-netflix-red border-t-transparent rounded-full animate-spin" />
          </div>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full">
              <thead>
                <tr className="border-b border-white/5">
                  <th className="text-left px-6 py-3 text-xs font-medium text-white/40 uppercase">Status</th>
                  <th className="text-left px-6 py-3 text-xs font-medium text-white/40 uppercase">Título</th>
                  <th className="text-left px-6 py-3 text-xs font-medium text-white/40 uppercase">Tipo</th>
                  <th className="text-left px-6 py-3 text-xs font-medium text-white/40 uppercase">TMDB</th>
                  <th className="text-left px-6 py-3 text-xs font-medium text-white/40 uppercase">Erro</th>
                </tr>
              </thead>
              <tbody>
                {visibleJobs.map((job) => {
                  const StatusIcon = statusIcons[job.Status] || Clock;
                  const statusColor = statusColors[job.Status] || 'text-white/50';
                  return (
                    <tr key={job.JobId} className="border-b border-white/5 hover:bg-white/5 transition-colors">
                      <td className="px-6 py-3">
                        <span className={`flex items-center gap-2 text-sm ${statusColor}`}>
                          <StatusIcon className="w-4 h-4" />
                          {job.Status}
                        </span>
                      </td>
                      <td className="px-6 py-3 text-sm max-w-xs truncate">{job.DetectedTitle || job.MatchedTitle || '—'}</td>
                      <td className="px-6 py-3 text-sm text-white/50">{job.MediaType || '—'}</td>
                      <td className="px-6 py-3 text-sm text-white/50">{job.TmdbId || '—'}</td>
                      <td className="px-6 py-3 text-sm text-red-400 max-w-xs truncate" title={job.FailureReason}>
                        {job.FailureReason ? (
                          <span className="flex items-center gap-1">
                            <AlertTriangle className="w-3 h-3" />
                            {compactFailureReason(job.FailureReason)}
                          </span>
                        ) : '—'}
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
      </div>
    </div>
  );
}
