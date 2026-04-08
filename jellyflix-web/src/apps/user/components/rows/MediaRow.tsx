import { ChevronLeft, ChevronRight } from 'lucide-react';
import useEmblaCarousel from 'embla-carousel-react';
import { Link } from 'react-router-dom';
import { MediaCard } from '../cards/MediaCard';
import type { BaseItem } from '@/lib/api/types';

interface MediaRowProps {
  title: string;
  items: BaseItem[];
  size?: 'sm' | 'md' | 'lg';
  showProgress?: boolean;
  actionLabel?: string;
  actionTo?: string;
}

export function MediaRow({ title, items, size = 'md', showProgress = true, actionLabel, actionTo }: MediaRowProps) {
  const [emblaRef, emblaApi] = useEmblaCarousel({
    align: 'start',
    containScroll: 'keepSnaps',
    dragFree: true,
    skipSnaps: false,
  });

  const scrollPrev = () => emblaApi?.scrollPrev();
  const scrollNext = () => emblaApi?.scrollNext();

  if (!items.length) return null;

  return (
    <section className="relative group/row mb-8 md:mb-12">
      <div className="mb-2 flex items-center justify-between px-4 md:mb-4 md:px-12">
        <h2 className="text-lg font-semibold md:text-xl">{title}</h2>
        {actionLabel && actionTo ? (
          <Link
            to={actionTo}
            className="text-xs font-medium uppercase tracking-[0.16em] text-white/46 transition-colors hover:text-white/78"
          >
            {actionLabel}
          </Link>
        ) : null}
      </div>

      <div className="relative">
        <button
          onClick={scrollPrev}
          className="absolute left-0 top-0 bottom-8 z-10 w-10 md:w-12 bg-netflix-black/70 hover:bg-netflix-black/90 flex items-center justify-center opacity-0 group-hover/row:opacity-100 transition-opacity"
          aria-label="Scroll left"
        >
          <ChevronLeft className="w-6 h-6" />
        </button>

        <div ref={emblaRef} className="overflow-hidden row-scroll pl-4 md:pl-12">
          <div className="flex gap-2 md:gap-3">
            {items.map((item) => (
              <MediaCard
                key={item.Id}
                item={item}
                size={size}
                showProgress={showProgress}
              />
            ))}
          </div>
        </div>

        <button
          onClick={scrollNext}
          className="absolute right-0 top-0 bottom-8 z-10 w-10 md:w-12 bg-netflix-black/70 hover:bg-netflix-black/90 flex items-center justify-center opacity-0 group-hover/row:opacity-100 transition-opacity"
          aria-label="Scroll right"
        >
          <ChevronRight className="w-6 h-6" />
        </button>
      </div>
    </section>
  );
}
