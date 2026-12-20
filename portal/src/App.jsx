import React, { useState, useEffect } from 'react';
import { Routes, Route, useLocation } from 'react-router-dom';
import Header from './components/Header';
import ShortcutsModal from './components/ShortcutsModal';
import GalleryPage from './pages/GalleryPage';
import RandomPage from './pages/RandomPage';
import RandomResultPage from './pages/RandomResultPage';
import SearchPage from './pages/SearchPage';
import SettingsPage from './pages/SettingsPage';
import { SettingsProvider } from './contexts/SettingsContext';
import { ToastProvider } from './contexts/ToastContext';
import useTheme from './hooks/useTheme';
import { isEditableTarget } from './lib/keyboard';

const FULLSCREEN_ROUTES = new Set(['/random-scroller', '/random-result']);

export default function App() {
  const { theme, toggleTheme } = useTheme();
  const { pathname } = useLocation();
  const isFullscreen = FULLSCREEN_ROUTES.has(pathname);
  const [shortcutsOpen, setShortcutsOpen] = useState(false);

  // Global '?' shortcut to toggle keyboard reference
  useEffect(() => {
    const onKeyDown = (e) => {
      if (e.key === '?' && !e.ctrlKey && !e.metaKey && !e.altKey && !isEditableTarget(e.target)) {
        e.preventDefault();
        setShortcutsOpen((prev) => !prev);
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, []);

  return (
    <SettingsProvider>
      <ToastProvider>
        <div className="app-shell">
          {!isFullscreen && <Header theme={theme} onToggleTheme={toggleTheme} />}
          <main className="main-content">
            <Routes>
              <Route path="/" element={<GalleryPage shortcutsOpen={shortcutsOpen} />} />
              <Route path="/random-scroller" element={<RandomPage shortcutsOpen={shortcutsOpen} />} />
              <Route path="/search" element={<SearchPage />} />
              <Route path="/random-result" element={<RandomResultPage shortcutsOpen={shortcutsOpen} />} />
              <Route
                path="/settings"
                element={<SettingsPage onOpenShortcuts={() => setShortcutsOpen(true)} />}
              />
            </Routes>
          </main>
        </div>
        <ShortcutsModal open={shortcutsOpen} onClose={() => setShortcutsOpen(false)} />
      </ToastProvider>
    </SettingsProvider>
  );
}
