import '../i18n';

import { Link, Slot, usePathname } from 'expo-router';
import { useEffect, useState } from 'react';
import { Pressable, ScrollView, StyleSheet, Text, useWindowDimensions, View } from 'react-native';
import { useTranslation } from 'react-i18next';

import { api } from '../api/client';
import { ChatPanel } from '../components/ChatPanel';
import { colors, Dot, ErrorBox, fonts, Loading } from '../components/ui';
import { initAuth, logout, type WebConfig } from '../lib/auth';
import { loadWebFonts } from '../lib/motion';

loadWebFonts();

const nav = [
  { href: '/', key: 'nav.inbox' },
  { href: '/tenders', key: 'nav.tenders' },
  { href: '/documents', key: 'nav.documents' },
  { href: '/vault', key: 'nav.vault' },
  { href: '/settings', key: 'nav.settings' },
] as const;

function useRunningAgents(ready: boolean) {
  const [n, setN] = useState({ running: 0, waiting: 0 });
  useEffect(() => {
    if (!ready) return;
    let alive = true;
    async function poll() {
      const queue = (await api.GET('/agents')).data?.queue ?? [];
      const running = queue.filter((q) => q.state === 'running').length;
      if (alive) setN({ running, waiting: queue.length - running });
    }
    void poll().catch(() => undefined);
    const timer = setInterval(() => void poll().catch(() => undefined), 4000);
    return () => { alive = false; clearInterval(timer); };
  }, [ready]);
  return n;
}

export default function RootLayout() {
  const { t } = useTranslation();
  const pathname = usePathname();
  const [config, setConfig] = useState<WebConfig | null>(null);
  const [failed, setFailed] = useState(false);
  const agents = useRunningAgents(!!config);
  const narrow = useWindowDimensions().width < 760;
  const [chatOpen, setChatOpen] = useState(false);
  const tenderMatch = pathname.match(/^\/tenders\/([0-9a-f-]{36})/);

  useEffect(() => {
    if (typeof window === 'undefined') return;
    const onKey = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault();
        setChatOpen((o) => !o);
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, []);

  useEffect(() => {
    initAuth().then(setConfig).catch(() => setFailed(true));
  }, []);

  if (failed) return <ErrorBox code="error.unauthenticated" onRetry={() => window.location.reload()} />;
  if (!config) return <Loading />;

  return (
    <View style={{ flex: 1, backgroundColor: colors.paper }}>
      <View style={s.header}>
        <Text style={s.brand}>{t('app.name')}</Text>
        <ScrollView horizontal showsHorizontalScrollIndicator={false} style={narrow ? { order: 3, width: '100%' } as object : { flex: 1 }}
          contentContainerStyle={s.nav}>
          {nav.map((n) => {
            const active = n.href === '/' ? pathname === '/' : pathname.startsWith(n.href);
            return (
              <Link key={n.href} href={n.href} style={[s.link, active && s.linkActive]}>
                {t(n.key)}
              </Link>
            );
          })}
        </ScrollView>
        <Link href="/agents" style={[s.pulse, pathname === '/agents' && s.linkActive]} accessibilityLiveRegion="polite">
          <View style={s.pulseInner}>
            <Dot tone={agents.running ? 'info' : agents.waiting ? 'warn' : 'ok'} pulse={agents.running > 0} />
            <Text style={s.pulseText}>
              {agents.running ? t('agents.running', { count: agents.running }) : agents.waiting ? t('agents.waiting', { count: agents.waiting }) : t('agents.idle')}
            </Text>
          </View>
        </Link>
        <Pressable onPress={() => setChatOpen((o) => !o)} accessibilityRole="button" style={[s.chatBtn, chatOpen && s.chatBtnOn]}>
          <Text style={[s.chatBtnText, chatOpen && { color: colors.sheet }]}>{t('chat.open')}</Text>
        </Pressable>
        {config.authMode === 'oidc' ? (
          <Pressable onPress={() => void logout()}><Text style={s.link}>{t('app.logout')}</Text></Pressable>
        ) : !narrow ? (
          <Text style={s.demo}>{t('app.demoMode')}</Text>
        ) : null}
      </View>
      <View style={{ flex: 1, flexDirection: 'row' }}>
        <View style={{ flex: 1 }}>
          <Slot />
        </View>
        {chatOpen ? <ChatPanel tenderId={tenderMatch?.[1]} narrow={narrow} onClose={() => setChatOpen(false)} /> : null}
      </View>
      <Text style={s.footer}>{t('app.disclaimer')}</Text>
    </View>
  );
}

const s = StyleSheet.create({
  header: { backgroundColor: colors.sheet, borderBottomWidth: 1, borderColor: colors.rule, paddingHorizontal: 20, paddingVertical: 10, flexDirection: 'row', flexWrap: 'wrap', alignItems: 'center', justifyContent: 'space-between', columnGap: 18, rowGap: 6 },
  brand: { fontFamily: fonts.display, color: colors.ink, fontSize: 20, fontWeight: '600' },
  nav: { flexDirection: 'row', gap: 2 },
  link: { fontFamily: fonts.text, color: colors.muted, paddingHorizontal: 10, paddingVertical: 6, borderRadius: 3, fontWeight: '600', fontSize: 16 },
  linkActive: { color: colors.ink, backgroundColor: colors.paper },
  pulse: { borderRadius: 3, paddingHorizontal: 4, paddingVertical: 2 },
  pulseInner: { flexDirection: 'row', alignItems: 'center', gap: 8 },
  pulseText: { fontFamily: fonts.text, fontSize: 14, color: colors.muted },
  demo: { fontFamily: fonts.text, color: '#7A4E00', backgroundColor: colors.attentionBg, paddingHorizontal: 6, fontSize: 13 },
  chatBtn: { borderWidth: 1, borderColor: colors.agent, borderRadius: 3, paddingHorizontal: 10, paddingVertical: 5 },
  chatBtnOn: { backgroundColor: colors.agent },
  chatBtnText: { fontFamily: fonts.text, fontSize: 15, fontWeight: '600', color: colors.agent },
  footer: { fontFamily: fonts.text, fontSize: 13, color: colors.muted, textAlign: 'center', padding: 8, borderTopWidth: 1, borderColor: colors.rule, backgroundColor: colors.sheet },
});
