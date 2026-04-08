import { Link } from 'react-router-dom';
import { Home } from 'lucide-react';

export function NotFound() {
  return (
    <div className="min-h-screen flex items-center justify-center bg-netflix-black">
      <div className="text-center">
        <h1 className="text-8xl font-bold text-netflix-red mb-4">404</h1>
        <p className="text-xl text-white/70 mb-8">Página não encontrada</p>
        <Link
          to="/"
          className="inline-flex items-center gap-2 bg-white text-black px-6 py-3 rounded font-semibold hover:bg-white/90 transition-colors"
        >
          <Home className="w-5 h-5" />
          Voltar ao início
        </Link>
      </div>
    </div>
  );
}
