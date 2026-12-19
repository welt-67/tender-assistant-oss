import Keycloak from 'keycloak-js';

import { apiBase } from './config';

export type WebConfig = {
  authMode: 'dev' | 'oidc';
  keycloakUrl: string;
  realm: string;
  clientId: string;
  adminEnabled: boolean;
};

let keycloak: Keycloak | null = null;
let config: WebConfig | null = null;

export function webConfig(): WebConfig | null {
  return config;
}

export async function initAuth(): Promise<WebConfig> {
  const res = await fetch(`${apiBase}/config.json`);
  config = (await res.json()) as WebConfig;
  if (config.authMode === 'oidc') {
    keycloak = new Keycloak({ url: config.keycloakUrl, realm: config.realm, clientId: config.clientId });
    await keycloak.init({ onLoad: 'login-required', pkceMethod: 'S256', checkLoginIframe: false });
  }
  return config;
}

export async function getToken(): Promise<string | undefined> {
  if (!keycloak) return undefined;
  try {
    await keycloak.updateToken(30);
  } catch {
    await keycloak.login();
  }
  return keycloak.token;
}

export async function logout(): Promise<void> {
  await keycloak?.logout({ redirectUri: window.location.origin });
}
