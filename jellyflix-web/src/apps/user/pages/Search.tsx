import { useCallback, useEffect, useMemo, useState } from 'react';
import { useNavigate, useSearchParams } from 'react-router-dom';
import { Search as SearchIcon, Film, Tv } from 'lucide-react';
import { useLatestItems, useSearch } from '@/lib/api/hooks';
import { MediaCard } from '../components/cards/MediaCard';
import { useUIStore } from '@/lib/store/ui';
import type { BaseItem } from '@/lib/api/types';

function useDebouncedValue<T>(value: T, delayMs: number): T {
  const [debounced, setDebounced] = useState(value);

  useEffect(() => {
    const timer = setTimeout(() => setDebounced(value), delayMs);
    return () => clearTimeout(timer);
  }, [value, delayMs]);

  return debounced;
}

function itemRecencyScore(item: BaseItem) {
  if (item.DateCreated) {
    const parsed = Date.parse(item.DateCreated);
    if (!Number.isNaN(parsed)) {
      return parsed;
    }
  }
  if (item.PremiereDate) {
    const parsed = Date.parse(item.PremiereDate);
    if (!Number.isNaN(parsed)) {
      return parsed;
    }
  }
  if (item.ProductionYear) {
    return Date.UTC(item.ProductionYear, 0, 1);
  }
  return 0;
}

export function Search() {
  const [searchParams] = useSearchParams();
  const navigate = useNavigate();
  const { setSearchQuery } = useUIStore();
  const query = (searchParams.get('q') || '').trim();
  const browseMode = searchParams.get('mode') === 'browse';
  const browseTypeParam = searchParams.get('type');
  const browseTitle = (searchParams.get('title') || '').trim();
  const initialType = browseTypeParam === 'Movie' || browseTypeParam === 'Series' ? browseTypeParam : undefined;
  const [includeTypes, setIncludeTypes] = useState<string | undefined>(initialType);

  const debouncedQuery = useDebouncedValue(query, 300);
  const { data: searchResults, isLoading: searchLoading } = useSearch(debouncedQuery, includeTypes, 50);
  const { data: browseItems, isLoading: browseLoading } = useLatestItems(
    { Limit: 500, IncludeItemTypes: includeTypes ?? 'Movie,Series' },
    browseMode,
  );

  useEffect(() => {
    setIncludeTypes(initialType);
  }, [initialType]);

  useEffect(() => {
    setSearchQuery(query);
  }, [query, setSearchQuery]);

  const handleTypeChange = useCallback((value: string | undefined) => {
    setIncludeTypes(value);
    if (browseMode) {
      const nextType = value ?? 'Movie,Series';
      const title = nextType === 'Movie' ? 'Movies' : nextType === 'Series' ? 'Series' : 'Catalog';
      navigate(`/search?mode=browse&type=${encodeURIComponent(nextType)}&title=${encodeURIComponent(title)}`, { replace: true });
    }
  }, [browseMode, navigate]);

  const types = useMemo(
    () => [
      { value: undefined as string | undefined, label: 'All', icon: SearchIcon },
      { value: 'Movie' as string, label: 'Movies', icon: Film },
      { value: 'Series' as string, label: 'Series', icon: Tv },
    ],
    [],
  );

  const items = useMemo(() => {
    if (browseMode) {
      return [...(browseItems ?? [])].sort((left, right) => itemRecencyScore(right) - itemRecencyScore(left));
    }
    return searchResults?.Items ?? [];
  }, [browseItems, browseMode, searchResults?.Items]);

  const isLoading = browseMode ? browseLoading : searchLoading;
  const totalResults = browseMode ? items.length : searchResults?.TotalRecordCount ?? 0;
  const heading = browseMode ? (browseTitle || (includeTypes === 'Movie' ? 'Movies' : includeTypes === 'Series' ? 'Series' : 'Catalog')) : `Results for "${query}"`;
  const showFilters = browseMode || query.length >= 2;

  return (
    <div className="animate-fade-in px-4 pt-20 md:px-12">
      <div className="mb-6 flex flex-col gap-2">
        <h1 className="text-2xl font-bold md:text-4xl">{heading}</h1>
        {(browseMode || query.length >= 2) && (
          <p className="text-sm text-white/50">
            {isLoading ? 'Loading catalog...' : `${totalResults} ${totalResults === 1 ? 'result' : 'results'}`}
          </p>
        )}
      </div>

      {showFilters && (
        <div className="mb-8 flex gap-2">
          {types.map(({ value, label, icon: Icon }) => (
            <button
              key={label}
              onClick={() => handleTypeChange(value)}
              className={`flex items-center gap-2 rounded-xl px-4 py-2 text-sm transition-colors ${
                includeTypes === value
                  ? 'bg-white text-black'
                  : 'bg-white/10 text-white hover:bg-white/20'
              }`}
            >
              <Icon className="h-4 w-4" />
              {label}
            </button>
          ))}
        </div>
      )}

      {(!browseMode && query.length < 2) ? (
        <div className="rounded-[2rem] border border-white/8 bg-white/[0.03] px-6 py-20 text-center">
          <SearchIcon className="mx-auto mb-4 h-16 w-16 text-netflix-gray" />
          <p className="text-lg text-white/72">Type at least 2 characters</p>
          <p className="mt-2 text-sm text-white/45">Search by titles, franchises, genres, or people in the catalog.</p>
        </div>
      ) : isLoading ? (
        <div className="flex justify-center py-20">
          <div className="h-8 w-8 animate-spin rounded-full border-2 border-netflix-red border-t-transparent" />
        </div>
      ) : items.length > 0 ? (
        <div className="grid grid-cols-2 gap-2 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-6 xl:grid-cols-7 2xl:grid-cols-8">
          {items.map((item) => (
            <MediaCard key={item.Id} item={item} layout="grid" size="sm" />
          ))}
        </div>
      ) : (
        <div className="py-20 text-center">
          <SearchIcon className="mx-auto mb-4 h-16 w-16 text-netflix-gray" />
          <p className="text-lg text-netflix-gray">No results found</p>
          <p className="mt-2 text-sm text-netflix-gray">Try searching for a different term</p>
        </div>
      )}
    </div>
  );
}
