import { useWatchlistItems } from '@/lib/api/hooks';
import { MediaRow } from '../components/rows/MediaRow';

export function Watchlist() {
  const { data: watchlistData, isLoading } = useWatchlistItems(200);
  const items = watchlistData?.Items ?? [];

  return (
    <div className="animate-fade-in px-4 pt-20 md:px-12">
      <div className="mb-8 flex flex-col gap-2">
        <h1 className="text-2xl font-bold md:text-4xl">Minha Lista</h1>
        <p className="text-sm text-white/56 md:text-base">
          Títulos salvos para assistir depois, continuar ou revisitar.
        </p>
      </div>

      {isLoading ? (
        <div className="flex justify-center py-24">
          <div className="h-8 w-8 animate-spin rounded-full border-2 border-netflix-red border-t-transparent" />
        </div>
      ) : items.length > 0 ? (
        <div className="-mx-4 md:-mx-12">
          <MediaRow title="Sua seleção" items={items} size="md" showProgress={false} />
        </div>
      ) : (
        <div className="rounded-[2rem] border border-white/8 bg-white/[0.03] px-6 py-20 text-center">
          <p className="text-lg text-white/72">Sua lista está vazia</p>
          <p className="mt-2 text-sm text-white/45">
            Use o botão de Minha Lista nos títulos para montá-la aqui em tempo real.
          </p>
        </div>
      )}
    </div>
  );
}
