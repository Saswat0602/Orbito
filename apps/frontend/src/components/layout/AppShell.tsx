'use client';

import * as React from 'react';
import { usePathname } from 'next/navigation';
import { Sidebar } from './Sidebar';
import { Navbar } from './Navbar';
import { KeyboardShortcutsDialog } from './KeyboardShortcutsDialog';
import { TaskDetailDrawer } from '@/features/tasks';
import { AiChatDrawer } from '@/features/ai-chat';
import { useAppDispatch } from '@/lib/store/hooks';
import { toggleAiChat } from '@/lib/store/slices/uiSlice';
import { Toaster } from 'sonner';

const STANDALONE_ROUTES = [
  '/login',
  '/register',
  '/forgot-password',
  '/reset-password',
  '/setup',
  '/public',
  '/invite',
  '/terms-of-service',
  '/privacy-policy',
  '/intro',
];

export function AppShell({ children }: { children: React.ReactNode }) {
  const pathname = usePathname();
  const dispatch = useAppDispatch();
  const isStandaloneRoute = STANDALONE_ROUTES.some((route) =>
    pathname?.startsWith(route)
  );

  // Global ⌘J / Ctrl+J listener for AI Copilot
  React.useEffect(() => {
    if (isStandaloneRoute) return;
    const handleKeyDown = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'j') {
        e.preventDefault();
        dispatch(toggleAiChat());
      }
    };
    window.addEventListener('keydown', handleKeyDown);
    return () => window.removeEventListener('keydown', handleKeyDown);
  }, [dispatch, isStandaloneRoute]);

  if (isStandaloneRoute) {
    return (
      <div className="min-h-screen w-full bg-[#09090b] text-zinc-100 antialiased selection:bg-zinc-800 selection:text-white">
        {children}
        <Toaster
          position="bottom-right"
          theme="dark"
          toastOptions={{
            style: {
              background: '#18181b',
              border: '1px solid #27272a',
              color: '#fafafa',
            },
          }}
        />
      </div>
    );
  }

  return (
    <div className="flex h-screen w-full overflow-hidden bg-[#09090b] text-zinc-100 antialiased relative">
      <Sidebar />
      <div className="flex-1 overflow-hidden flex flex-col bg-[#09090b]">
        <Navbar />
        <main className="flex-1 overflow-y-auto flex flex-col bg-[#09090b]">
          {children}
        </main>
      </div>
      <TaskDetailDrawer />
      <AiChatDrawer />
      <KeyboardShortcutsDialog />

      <Toaster
        position="bottom-right"
        theme="dark"
        toastOptions={{
          style: {
            background: '#18181b',
            border: '1px solid #27272a',
            color: '#fafafa',
          },
        }}
      />
    </div>
  );
}

