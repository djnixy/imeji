import React from 'react';
import { Routes, Route, useLocation } from 'react-router-dom';
import Header from './components/Header';
import GalleryPage from './pages/GalleryPage';
import RandomPage from './pages/RandomPage';
import RandomResultPage from './pages/RandomResultPage';
import SearchPage from './pages/SearchPage';
import SettingsPage from './pages/SettingsPage';
import { SettingsProvider } from './contexts/SettingsContext';
import { ToastProvider } from './contexts/ToastContext';
import useTheme from './hooks/useTheme';

const FULLSCREEN_ROUTES = new Set(['/random-scroller', '/random-result']);

export default function App() {
  const { theme, toggleTheme } = useTheme();
  const { pathname } = useLocation();
  const isFullscreen = FULLSCREEN_ROUTES.has(pathname);

  return (
    <SettingsProvider>
      <ToastProvider>
        <div className="app-shell">
          {!isFullscreen && <Header theme={theme} onToggleTheme={toggleTheme} />}
          <main className="main-content">
            <Routes>
              <Route path="/" element={<GalleryPage />} />
              <Route path="/random-scroller" element={<RandomPage />} />
              <Route path="/search" element={<SearchPage />} />
              <Route path="/random-result" element={<RandomResultPage />} />
              <Route path="/settings" element={<SettingsPage />} />
            </Routes>
          </main>
        </div>
      </ToastProvider>
    </SettingsProvider>
  );
}
