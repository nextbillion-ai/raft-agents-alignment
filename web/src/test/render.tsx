import type { ReactElement, ReactNode } from 'react';
import { render, type RenderOptions } from '@testing-library/react';
import { ThemeProvider, ToastProvider, TooltipProvider } from '@botiverse/raft-ui';

function TestProviders({ children }: { children: ReactNode }) {
  return (
    <ThemeProvider defaultMode="light" storageKey="test-raft-agents-alignment-theme">
      <TooltipProvider>
        <ToastProvider>{children}</ToastProvider>
      </TooltipProvider>
    </ThemeProvider>
  );
}

export function renderWithProviders(ui: ReactElement, options?: Omit<RenderOptions, 'wrapper'>) {
  return render(ui, { wrapper: TestProviders, ...options });
}
