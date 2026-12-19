import { useEffect, useRef } from 'react';
import { Animated, Easing, StyleSheet, Text, View } from 'react-native';
import { useTranslation } from 'react-i18next';

import { tMessage } from '../i18n';
import { useReducedMotion } from '../lib/motion';
import type { Signal } from '../lib/signals';
import { colors, Dot, fonts } from './ui';

const tone = (s: Signal) =>
  s.state === 'failed' ? 'bad' : s.state === 'needs_input' ? 'warn' : s.actor === 'user' ? 'neutral' : s.state === 'done' ? 'ok' : 'info';

function Entry({ s, last }: { s: Signal; last: boolean }) {
  const { t } = useTranslation();
  const reduced = useReducedMotion();
  const appear = useRef(new Animated.Value(reduced ? 1 : 0)).current;
  useEffect(() => {
    if (reduced) return;
    Animated.timing(appear, { toValue: 1, duration: 360, easing: Easing.out(Easing.cubic), useNativeDriver: false }).start();
  }, [appear, reduced]);
  const live = s.state === 'progress' || s.state === 'started';
  const params = s.message.params?.category ? { ...s.message.params, category: t(String(s.message.params.category)) } : s.message.params;
  const status = s.message.params?.status ? { ...params, status: t(`tenderStatus.${String(s.message.params.status)}`) } : params;
  return (
    <Animated.View style={[st.entry, { opacity: appear, transform: [{ translateY: appear.interpolate({ inputRange: [0, 1], outputRange: [6, 0] }) }] }]}>
      <View style={st.gutter}>
        <View style={st.dotWrap}><Dot tone={tone(s)} pulse={live} /></View>
        {!last && <View style={st.line} />}
      </View>
      <View style={{ flex: 1, paddingBottom: 12 }}>
        <Text style={st.actor}>{t(`agent.${s.actor}`)}</Text>
        <Text style={[st.msg, s.state === 'needs_input' && st.needs]}>{tMessage({ key: s.message.key, params: status })}</Text>
        {live && <Progress />}
      </View>
    </Animated.View>
  );
}

function Progress() {
  const reduced = useReducedMotion();
  const x = useRef(new Animated.Value(0)).current;
  useEffect(() => {
    if (reduced) return;
    const loop = Animated.loop(Animated.timing(x, { toValue: 1, duration: 1400, easing: Easing.inOut(Easing.quad), useNativeDriver: false }));
    loop.start();
    return () => loop.stop();
  }, [reduced, x]);
  return (
    <View style={st.track}>
      <Animated.View style={[st.bar, { left: x.interpolate({ inputRange: [0, 1], outputRange: ['-30%', '100%'] }) }]} />
    </View>
  );
}

export function AgentTrail({ signals, title }: { signals: Signal[]; title?: string }) {
  const { t } = useTranslation();
  return (
    <View accessibilityLabel={t('trail.title')}>
      {title !== '' && <Text style={st.title}>{title ?? t('trail.title')}</Text>}
      {signals.length === 0 && <Text style={[st.msg, { color: colors.muted }]}>{t('trail.empty')}</Text>}
      {signals.map((s, i) => <Entry key={s.id + s.state} s={s} last={i === signals.length - 1} />)}
    </View>
  );
}

const st = StyleSheet.create({
  title: { fontFamily: fonts.text, fontSize: 15, fontWeight: '600', color: colors.muted, marginBottom: 10 },
  entry: { flexDirection: 'row', gap: 10 },
  gutter: { width: 10, alignItems: 'center' },
  dotWrap: { height: 20, justifyContent: 'center' },
  line: { flex: 1, width: 1, backgroundColor: colors.rule },
  actor: { fontFamily: fonts.text, fontSize: 14, fontWeight: '700', color: colors.agent, lineHeight: 20 },
  msg: { fontFamily: fonts.text, fontSize: 15, color: colors.ink, lineHeight: 21 },
  needs: { backgroundColor: colors.attentionBg, alignSelf: 'flex-start', paddingHorizontal: 3 },
  track: { height: 2, backgroundColor: colors.agentBg, marginTop: 6, overflow: 'hidden', borderRadius: 1 },
  bar: { position: 'absolute', top: 0, bottom: 0, width: '30%', backgroundColor: colors.agent },
});
