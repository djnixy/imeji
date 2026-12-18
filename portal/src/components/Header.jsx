import React from 'react';
import { Link, NavLink } from 'react-router-dom';
import {
  BrandMark,
  ShuffleIcon,
  SearchIcon,
  SettingsIcon,
  SunIcon,
  MoonIcon,
} from './Icons';

export default function Header({ theme, onToggleTheme }) {
  return (
    <header className="app-header">
      <Link to="/" className="brand-link" aria-label="imeji Home">
        <BrandMark size={20} />
        <span>imeji</span>
      </Link>

      <nav className="header-nav" aria-label="Primary">
        <Link to="/random-scroller" className="nav-link" title="Random scroller">
          <ShuffleIcon size={15} />
          <span className="nav-link-label">Random</span>
        </Link>

        <NavLink
          to="/search"
          className={({ isActive }) => `nav-link${isActive ? ' active' : ''}`}
          title="Random search"
        >
          <SearchIcon size={15} />
          <span className="nav-link-label">Search</span>
        </NavLink>

        <span className="nav-divider" aria-hidden="true" />

        <button
          type="button"
          className="icon-btn"
          onClick={onToggleTheme}
          title={`Switch to ${theme === 'dark' ? 'light' : 'dark'} theme`}
          aria-label={`Switch to ${theme === 'dark' ? 'light' : 'dark'} theme`}
        >
          {theme === 'dark' ? <SunIcon size={16} /> : <MoonIcon size={16} />}
        </button>

        <NavLink
          to="/settings"
          className={({ isActive }) => `icon-btn${isActive ? ' active' : ''}`}
          title="Settings"
          aria-label="Settings"
        >
          <SettingsIcon size={16} />
        </NavLink>
      </nav>
    </header>
  );
}
