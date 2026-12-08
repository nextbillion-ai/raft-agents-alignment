import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import '@botiverse/raft-ui/fonts.css';
import './index.css';
import { ThemeProvider, ToastProvider, TooltipProvider } from '@botiverse/raft-ui';
import App from './App';

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <ThemeProvider defaultMode="system" storageKey="raft-agents-alignment-theme">
      <TooltipProvider>
        <ToastProvider>
          <App />
        </ToastProvider>
      </TooltipProvider>
    </ThemeProvider>
  </StrictMode>,
);
