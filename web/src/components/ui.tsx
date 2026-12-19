import { useEffect, useRef, type ReactNode } from 'react';
import { ActivityIndicator, Animated, Easing, Platform, Pressable, ScrollView, StyleSheet, Text, TextInput, View, type TextStyle, type ViewStyle } from 'react-native';
import { useTranslation } from 'react-i18next';

import { useReducedMotion } from '../lib/motion';

export const colors = {
  ink: '#2A2F33',
  anthracite: '#383E42',
  paper: '#EDEFEC',
  sheet: '#FFFFFF',
  rule: '#C9CEC9',
  muted: '#5F676B',
  agent: '#005387',
  agentBg: '#E3EEF5',
  attention: '#F9A800',
  highlight: '#FFE58A',
  attentionBg: '#FFF6D6',
  ok: '#237F52',
  okBg: '#E2F1E8',
  stop: '#A02128',
  stopBg: '#F8E4E4',
  primary: '#383E42',
  text: '#2A2F33',
  border: '#C9CEC9',
  bg: '#EDEFEC',
  card: '#FFFFFF',
  warn: '#8A5A00',
  warnBg: '#FFF6D6',
  bad: '#A02128',
  badBg: '#F8E4E4',
  info: '#005387',
  infoBg: '#E3EEF5',
};

export const fonts = {
  text: Platform.select({ web: 'Barlow, "Helvetica Neue", Arial, sans-serif', default: undefined }),
  display: Platform.select({ web: '"Barlow Semi Condensed", Barlow, "Arial Narrow", sans-serif', default: undefined }),
};

export function Screen({ children, wide }: { children: ReactNode; wide?: boolean }) {
  return (
    <ScrollView style={{ backgroundColor: colors.paper }} contentContainerStyle={s.screen}>
      <View style={[s.inner, wide && { maxWidth: 1240 }]}>{children}</View>
    </ScrollView>
  );
}

export function H1({ children, style }: { children: ReactNode; style?: TextStyle }) {
  return <Text style={[s.h1, style]} accessibilityRole="header">{children}</Text>;
}

export function H2({ children, style }: { children: ReactNode; style?: TextStyle }) {
  return <Text style={[s.h2, style]} accessibilityRole="header">{children}</Text>;
}

export function P({ children, muted, style, numberOfLines }: { children: ReactNode; muted?: boolean; style?: TextStyle | TextStyle[]; numberOfLines?: number }) {
  return <Text numberOfLines={numberOfLines} style={[s.p, muted && { color: colors.muted }, style]}>{children}</Text>;
}

export function Num({ children, color = colors.ink, size = 34 }: { children: ReactNode; color?: string; size?: number }) {
  return <Text style={{ fontFamily: fonts.display, fontWeight: '600', fontSize: size, lineHeight: size * 1.05, color, fontVariant: ['tabular-nums'] }}>{children}</Text>;
}

export function Card({ children, style }: { children: ReactNode; style?: ViewStyle | ViewStyle[] }) {
  return <View style={[s.card, style]}>{children}</View>;
}

export function Row({ children, style }: { children: ReactNode; style?: ViewStyle | ViewStyle[] }) {
  return <View style={[s.row, style]}>{children}</View>;
}

type Tone = 'ok' | 'warn' | 'bad' | 'info' | 'neutral';
const toneColors: Record<Tone, [string, string]> = {
  ok: [colors.ok, colors.okBg],
  warn: ['#7A4E00', colors.attentionBg],
  bad: [colors.stop, colors.stopBg],
  info: [colors.agent, colors.agentBg],
  neutral: [colors.muted, '#E3E6E2'],
};

export function Badge({ label, tone = 'neutral' }: { label: string; tone?: Tone }) {
  const [fg, bg] = toneColors[tone];
  return (
    <View style={[s.badge, { backgroundColor: bg }]}>
      <Text style={[s.badgeText, { color: fg }]}>{label}</Text>
    </View>
  );
}

export function Dot({ tone, pulse }: { tone: Tone; pulse?: boolean }) {
  const reduced = useReducedMotion();
  const v = useRef(new Animated.Value(1)).current;
  useEffect(() => {
    if (!pulse || reduced) return;
    const loop = Animated.loop(Animated.sequence([
      Animated.timing(v, { toValue: 0.3, duration: 700, easing: Easing.inOut(Easing.quad), useNativeDriver: false }),
      Animated.timing(v, { toValue: 1, duration: 700, easing: Easing.inOut(Easing.quad), useNativeDriver: false }),
    ]));
    loop.start();
    return () => loop.stop();
  }, [pulse, reduced, v]);
  return <Animated.View style={{ width: 8, height: 8, borderRadius: 4, backgroundColor: toneColors[tone][0], opacity: v }} />;
}

export function Banner({ text, tone = 'warn' }: { text: string; tone?: Tone }) {
  const [fg, bg] = toneColors[tone];
  return (
    <View style={[s.banner, { backgroundColor: bg, borderLeftColor: tone === 'warn' ? colors.attention : fg }]}>
      <Text style={[s.p, { color: fg }]}>{text}</Text>
    </View>
  );
}

export function Button({ label, onPress, kind = 'primary', disabled, small }: {
  label: string; onPress: () => void; kind?: 'primary' | 'secondary' | 'danger' | 'link' | 'ok'; disabled?: boolean; small?: boolean;
}) {
  const st = { primary: s.btnPrimary, secondary: s.btnSecondary, danger: s.btnDanger, link: s.btnLink, ok: s.btnOk }[kind];
  const tx = kind === 'primary' || kind === 'ok' ? s.btnTextPrimary : kind === 'danger' ? s.btnTextDanger : s.btnTextSecondary;
  return (
    <Pressable accessibilityRole="button" onPress={onPress} disabled={disabled}
      style={({ pressed }) => [s.btn, small && s.btnSmall, st, disabled && { opacity: 0.5 }, pressed && { opacity: 0.8 }]}>
      <Text style={[tx, small && { fontSize: 14 }]}>{label}</Text>
    </Pressable>
  );
}

export function Field({ label, value, onChange, multiline, placeholder, secure }: {
  label: string; value: string; onChange: (v: string) => void; multiline?: boolean; placeholder?: string; secure?: boolean;
}) {
  return (
    <View style={{ marginBottom: 10, flexGrow: 1, minWidth: 200 }}>
      <Text style={s.label}>{label}</Text>
      <TextInput
        accessibilityLabel={label}
        style={[s.input, multiline && { minHeight: 70, textAlignVertical: 'top' }]}
        value={value}
        onChangeText={onChange}
        multiline={multiline}
        placeholder={placeholder}
        placeholderTextColor={colors.muted}
        secureTextEntry={secure}
        autoCapitalize={secure ? 'none' : undefined}
        autoCorrect={secure ? false : undefined}
      />
    </View>
  );
}

export function Loading() {
  const { t } = useTranslation();
  return (
    <View style={{ padding: 24, alignItems: 'center' }}>
      <ActivityIndicator color={colors.agent} />
      <P muted>{t('app.loading')}</P>
    </View>
  );
}

export function ErrorBox({ code, onRetry }: { code: string; onRetry?: () => void }) {
  const { t } = useTranslation();
  return (
    <Card style={{ borderLeftWidth: 3, borderLeftColor: colors.stop }}>
      <P style={{ color: colors.stop }}>{t(code, { defaultValue: t('error.generic') })}</P>
      {onRetry && <Button kind="secondary" label={t('app.retry')} onPress={onRetry} />}
    </Card>
  );
}

export function Tabs<K extends string>({ tabs, value, onChange }: { tabs: { key: K; label: string; count?: number }[]; value: K; onChange: (k: K) => void }) {
  return (
    <View style={s.tabs} accessibilityRole="tablist">
      {tabs.map((tab) => {
        const active = tab.key === value;
        return (
          <Pressable key={tab.key} accessibilityRole="tab" accessibilityState={{ selected: active }}
            onPress={() => onChange(tab.key)} style={[s.tab, active && s.tabActive]}>
            <Text style={[s.tabText, active && s.tabTextActive]}>{tab.label}</Text>
            {tab.count ? <View style={s.tabCount}><Text style={s.tabCountText}>{tab.count}</Text></View> : null}
          </Pressable>
        );
      })}
    </View>
  );
}

const s = StyleSheet.create({
  screen: { padding: 20, alignItems: 'center' },
  inner: { width: '100%', maxWidth: 980 },
  h1: { fontFamily: fonts.display, fontSize: 30, lineHeight: 34, fontWeight: '600', color: colors.ink, marginBottom: 12 },
  h2: { fontFamily: fonts.text, fontSize: 18, lineHeight: 24, fontWeight: '600', color: colors.ink, marginTop: 8, marginBottom: 8 },
  p: { fontFamily: fonts.text, fontSize: 16, color: colors.ink, lineHeight: 23 },
  card: { backgroundColor: colors.sheet, borderRadius: 3, borderWidth: 1, borderColor: colors.rule, padding: 16, marginBottom: 12, gap: 6 },
  row: { flexDirection: 'row', flexWrap: 'wrap', alignItems: 'center', gap: 8 },
  badge: { borderRadius: 2, paddingHorizontal: 8, paddingVertical: 2, alignSelf: 'flex-start' },
  badgeText: { fontFamily: fonts.text, fontSize: 14, fontWeight: '600' },
  banner: { borderLeftWidth: 3, padding: 10, marginVertical: 6 },
  btn: { borderRadius: 3, paddingHorizontal: 16, paddingVertical: 9, alignSelf: 'flex-start' },
  btnSmall: { paddingHorizontal: 10, paddingVertical: 5 },
  btnPrimary: { backgroundColor: colors.anthracite },
  btnOk: { backgroundColor: colors.ok },
  btnSecondary: { backgroundColor: colors.sheet, borderWidth: 1, borderColor: colors.rule },
  btnDanger: { backgroundColor: colors.sheet, borderWidth: 1, borderColor: colors.stop },
  btnLink: { paddingHorizontal: 0, paddingVertical: 2 },
  btnTextPrimary: { fontFamily: fonts.text, color: '#fff', fontWeight: '600', fontSize: 15 },
  btnTextSecondary: { fontFamily: fonts.text, color: colors.anthracite, fontWeight: '600', fontSize: 15, textDecorationLine: 'none' },
  btnTextDanger: { fontFamily: fonts.text, color: colors.stop, fontWeight: '600', fontSize: 15 },
  label: { fontFamily: fonts.text, fontSize: 14, color: colors.muted, marginBottom: 4 },
  input: { fontFamily: fonts.text, borderWidth: 1, borderColor: colors.rule, borderRadius: 3, padding: 9, backgroundColor: '#fff', fontSize: 16 },
  tabs: { flexDirection: 'row', flexWrap: 'wrap', borderBottomWidth: 1, borderColor: colors.rule, marginBottom: 14 },
  tab: { flexDirection: 'row', alignItems: 'center', gap: 6, paddingHorizontal: 14, paddingVertical: 10, borderBottomWidth: 2, borderColor: 'transparent', marginBottom: -1 },
  tabActive: { borderColor: colors.ink },
  tabText: { fontFamily: fonts.text, color: colors.muted, fontWeight: '600', fontSize: 16 },
  tabTextActive: { color: colors.ink },
  tabCount: { backgroundColor: colors.highlight, borderRadius: 2, paddingHorizontal: 6 },
  tabCountText: { fontFamily: fonts.display, fontWeight: '600', color: colors.ink, fontSize: 14 },
});
