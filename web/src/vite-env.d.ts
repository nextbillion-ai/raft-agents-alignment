/// <reference types="vite/client" />

interface AppRuntimeConfig {
  basePath?: string;
  appName?: string;
}

declare global {
  interface Window {
    __APP_CONFIG__?: AppRuntimeConfig;
  }
}

export {};
