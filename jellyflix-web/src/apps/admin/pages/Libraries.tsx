import { useQuery } from '@tanstack/react-query';
import { api } from '@/lib/api/client';
import { FolderOpen, Film, Tv, Music, Image, Book } from 'lucide-react';

interface Library {
  Id: string;
  Name: string;
  CollectionType: string;
  Path: string;
  ItemCount: number;
}

const typeIcons: Record<string, typeof Film> = {
  movies: Film,
  tvshows: Tv,
  music: Music,
  photos: Image,
  books: Book,
};

export function Libraries() {
  const { data: libraries, isLoading } = useQuery({
    queryKey: ['admin', 'libraries'],
    queryFn: () => api.get<Library[]>('/api/Library/VirtualFolders'),
  });

  return (
    <div className="animate-fade-in">
      <h1 className="text-2xl font-bold mb-8">Libraries</h1>

      {isLoading ? (
        <div className="flex justify-center py-20">
          <div className="w-8 h-8 border-2 border-netflix-red border-t-transparent rounded-full animate-spin" />
        </div>
      ) : (
        <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-4">
          {libraries?.map((lib) => {
            const Icon = typeIcons[lib.CollectionType] || FolderOpen;
            return (
              <div key={lib.Id} className="bg-netflix-dark rounded-lg p-6 border border-white/10 hover:border-white/20 transition-colors">
                <div className="flex items-start justify-between mb-4">
                  <div className="p-3 bg-netflix-red/10 rounded-lg">
                    <Icon className="w-6 h-6 text-netflix-red" />
                  </div>
                  <span className="text-xs text-white/40 font-mono">{lib.Id.slice(0, 8)}</span>
                </div>
                <h3 className="font-semibold mb-1">{lib.Name}</h3>
                <p className="text-sm text-white/50 mb-3 truncate">{lib.Path}</p>
                <div className="flex items-center justify-between text-sm">
                  <span className="text-white/40">{lib.CollectionType || 'mixed'}</span>
                  <span className="text-white/60">{lib.ItemCount || '—'} itens</span>
                </div>
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
}
