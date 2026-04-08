import { Globe, Palette, Server, Shield } from 'lucide-react';
import { useIngestionSummary } from '@/lib/api/hooks';

const securityRows = [
  { label: 'Autenticação web', value: 'Token nativo + sessão HTTP-only' },
  { label: 'Stream protegido', value: 'Cookie same-origin, sem token em URL' },
  { label: 'Skip intro', value: 'Baseado em sidecars e segmentos do ingestion' },
];

const appearanceRows = [
  { label: 'Marca', value: 'Jellyflix' },
  { label: 'Tipografia', value: 'Netflix Sans' },
  { label: 'Tema', value: 'Dark cinema / streaming-first' },
];

export function Settings() {
  const { data: ingestionSummary } = useIngestionSummary();
  const publicUrl = typeof window === 'undefined' ? '' : window.location.origin;

  return (
    <div className="animate-fade-in">
      <div className="mb-8">
        <h1 className="text-2xl font-bold">Effective settings</h1>
        <p className="mt-2 max-w-3xl text-sm leading-6 text-white/55">
          Esta área mostra o estado operacional e as convenções ativas do Jellyflix. Ajustes sensíveis continuam
          centralizados no backend, no runtime e no deploy, para evitar divergência entre UI e produção.
        </p>
      </div>

      <div className="grid gap-6 xl:grid-cols-2">
        <section className="rounded-2xl border border-white/10 bg-netflix-dark p-6">
          <h2 className="mb-4 flex items-center gap-2 font-semibold">
            <Server className="h-5 w-5 text-netflix-red" />
            Runtime
          </h2>
          <dl className="space-y-3 text-sm">
            <div className="flex items-start justify-between gap-6">
              <dt className="text-white/45">URL pública atual</dt>
              <dd className="text-right text-white/86">{publicUrl || 'Indisponível no cliente atual'}</dd>
            </div>
            <div className="flex items-start justify-between gap-6">
              <dt className="text-white/45">Frontend</dt>
              <dd className="text-right text-white/86">SPA servida pelo media-backend</dd>
            </div>
            <div className="flex items-start justify-between gap-6">
              <dt className="text-white/45">Sessões ativas</dt>
              <dd className="text-right text-white/86">Store em memória com poda automática</dd>
            </div>
            <div className="flex items-start justify-between gap-6">
              <dt className="text-white/45">Observed ingestion</dt>
              <dd className="text-right text-white/86">
                {ingestionSummary ? `${ingestionSummary.Total} jobs no resumo atual` : 'Resumo carregando'}
              </dd>
            </div>
          </dl>
        </section>

        <section className="rounded-2xl border border-white/10 bg-netflix-dark p-6">
          <h2 className="mb-4 flex items-center gap-2 font-semibold">
            <Shield className="h-5 w-5 text-netflix-red" />
            Segurança
          </h2>
          <dl className="space-y-3 text-sm">
            {securityRows.map((row) => (
              <div key={row.label} className="flex items-start justify-between gap-6">
                <dt className="text-white/45">{row.label}</dt>
                <dd className="text-right text-white/86">{row.value}</dd>
              </div>
            ))}
          </dl>
        </section>

        <section className="rounded-2xl border border-white/10 bg-netflix-dark p-6">
          <h2 className="mb-4 flex items-center gap-2 font-semibold">
            <Palette className="h-5 w-5 text-netflix-red" />
            Aparência
          </h2>
          <dl className="space-y-3 text-sm">
            {appearanceRows.map((row) => (
              <div key={row.label} className="flex items-start justify-between gap-6">
                <dt className="text-white/45">{row.label}</dt>
                <dd className="text-right text-white/86">{row.value}</dd>
              </div>
            ))}
          </dl>
        </section>

        <section className="rounded-2xl border border-white/10 bg-netflix-dark p-6">
          <h2 className="mb-4 flex items-center gap-2 font-semibold">
            <Globe className="h-5 w-5 text-netflix-red" />
            Governança
          </h2>
          <div className="space-y-3 text-sm leading-6 text-white/70">
            <p>
              Preferências do usuário continuam persistidas via API e display preferences. Configuração de servidor,
              proxy, auth e ingestão permanece fora da SPA para evitar drift entre interface e runtime real.
            </p>
            <p>
              Quando precisarmos editar branding, roots, tokens, Cast receiver ou política operacional, o ajuste deve
              acontecer no backend, env vars e documentação de deploy, não em um formulário local desconectado.
            </p>
          </div>
        </section>
      </div>
    </div>
  );
}
