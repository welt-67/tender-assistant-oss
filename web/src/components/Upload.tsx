import * as DocumentPicker from 'expo-document-picker';
import { useEffect, useRef, useState, type ReactNode } from 'react';
import { Animated, Easing, Platform, Pressable, StyleSheet, Text, View } from 'react-native';
import { useTranslation } from 'react-i18next';

import { useReducedMotion } from '../lib/motion';
import { Button, colors, fonts } from './ui';

export type PickedFile = { name: string; file?: File };
export type SheetStage = 'uploading' | 'reading' | 'analysing' | 'done' | 'failed';

export function DropZone({ label, hint, onFiles, busy, compact }: {
  label: string; hint: string; onFiles: (files: PickedFile[]) => void; busy?: boolean; compact?: boolean;
}) {
  const ref = useRef<any>(null);
  const [over, setOver] = useState(false);
  useEffect(() => {
    if (Platform.OS !== 'web') return;
    const el = ref.current as unknown as HTMLElement | null;
    if (!el) return;
    const enter = (e: DragEvent) => { e.preventDefault(); setOver(true); };
    const leave = () => setOver(false);
    const drop = (e: DragEvent) => {
      e.preventDefault();
      setOver(false);
      const files = Array.from(e.dataTransfer?.files ?? []).map((f) => ({ name: f.name, file: f }));
      if (files.length) onFiles(files);
    };
    el.addEventListener('dragover', enter);
    el.addEventListener('dragleave', leave);
    el.addEventListener('drop', drop);
    return () => {
      el.removeEventListener('dragover', enter);
      el.removeEventListener('dragleave', leave);
      el.removeEventListener('drop', drop);
    };
  }, [onFiles]);
  async function pick() {
    const res = await DocumentPicker.getDocumentAsync({ multiple: true, copyToCacheDirectory: false });
    if (res.canceled) return;
    onFiles(res.assets.map((a) => ({ name: a.name, file: a.file })));
  }
  return (
    <Pressable ref={ref} onPress={() => void pick()} disabled={busy} accessibilityRole="button" accessibilityLabel={label}
      style={[st.zone, compact && { paddingVertical: 14 }, over && st.zoneOver]}>
      <Text style={st.zoneLabel}>{label}</Text>
      <Text style={st.zoneHint}>{hint}</Text>
    </Pressable>
  );
}

function PageIcon({ scanning, tone }: { scanning: boolean; tone: string }) {
  const reduced = useReducedMotion();
  const y = useRef(new Animated.Value(0)).current;
  useEffect(() => {
    if (!scanning || reduced) return;
    y.setValue(0);
    const loop = Animated.loop(Animated.timing(y, { toValue: 1, duration: 1100, easing: Easing.inOut(Easing.sin), useNativeDriver: false }));
    loop.start();
    return () => loop.stop();
  }, [scanning, reduced, y]);
  return (
    <View style={[st.page, { borderColor: tone }]}>
      {[0, 1, 2, 3, 4].map((i) => <View key={i} style={[st.pageLine, { width: i === 4 ? '50%' : '80%' }]} />)}
      {scanning && !reduced && (
        <Animated.View style={[st.scan, { top: y.interpolate({ inputRange: [0, 1], outputRange: ['4%', '92%'] }) }]} />
      )}
    </View>
  );
}

export function FileSheet({ name, stage, detail, children, onRetry }: {
  name: string; stage: SheetStage; detail?: string; children?: ReactNode; onRetry?: () => void;
}) {
  const { t } = useTranslation();
  const tone = stage === 'failed' ? colors.stop : stage === 'done' ? colors.ok : colors.agent;
  const steps: SheetStage[] = ['uploading', 'reading', 'analysing', 'done'];
  const at = steps.indexOf(stage);
  return (
    <View style={st.sheet}>
      <PageIcon scanning={stage === 'reading' || stage === 'analysing'} tone={tone} />
      <View style={{ flex: 1, gap: 4 }}>
        <Text style={st.name} numberOfLines={1}>{name}</Text>
        {stage === 'failed' ? (
          <Text style={[st.stage, { color: colors.stop }]}>{detail ?? t('upload.stage.failed')}</Text>
        ) : (
          <View style={st.steps}>
            {steps.map((s, i) => (
              <Text key={s} style={[st.step, (i < at || stage === 'done') && st.stepDone, i === at && stage !== 'done' && st.stepNow]}>
                {i === at && detail ? detail : t(`upload.stage.${s}`)}
              </Text>
            ))}
          </View>
        )}
        {children}
        {stage === 'failed' && onRetry && <Button small kind="secondary" label={t('app.retry')} onPress={onRetry} />}
      </View>
    </View>
  );
}

const st = StyleSheet.create({
  zone: { borderWidth: 1.5, borderStyle: 'dashed', borderColor: colors.agent, borderRadius: 3, backgroundColor: colors.sheet,
    paddingVertical: 26, paddingHorizontal: 16, alignItems: 'center', gap: 4, marginBottom: 12 },
  zoneOver: { backgroundColor: colors.agentBg, borderStyle: 'solid' },
  zoneLabel: { fontFamily: fonts.text, fontSize: 17, fontWeight: '600', color: colors.agent },
  zoneHint: { fontFamily: fonts.text, fontSize: 14, color: colors.muted, textAlign: 'center' },
  sheet: { flexDirection: 'row', gap: 14, backgroundColor: colors.sheet, borderWidth: 1, borderColor: colors.rule, borderRadius: 3, padding: 12, marginBottom: 8 },
  page: { width: 34, height: 44, borderWidth: 1.5, borderRadius: 2, backgroundColor: '#fff', padding: 5, gap: 4, overflow: 'hidden' },
  pageLine: { height: 2, backgroundColor: colors.rule },
  scan: { position: 'absolute', left: 0, right: 0, height: 2, backgroundColor: colors.agent, shadowColor: colors.agent, shadowOpacity: 0.6, shadowRadius: 4 },
  name: { fontFamily: fonts.text, fontSize: 16, fontWeight: '600', color: colors.ink },
  stage: { fontFamily: fonts.text, fontSize: 14 },
  steps: { flexDirection: 'row', flexWrap: 'wrap', gap: 4 },
  step: { fontFamily: fonts.text, fontSize: 13, color: '#9AA19D', paddingHorizontal: 6, paddingVertical: 1, borderRadius: 2, backgroundColor: '#F1F3F0' },
  stepDone: { color: colors.ok, backgroundColor: colors.okBg },
  stepNow: { color: '#fff', backgroundColor: colors.agent },
});
