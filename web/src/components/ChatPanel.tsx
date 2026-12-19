import { useCallback, useEffect, useRef, useState } from 'react';
import { Pressable, ScrollView, StyleSheet, Text, TextInput, View, type ScrollViewInstance } from 'react-native';
import { useTranslation } from 'react-i18next';

import { api, ApiError, unwrap, type Schemas } from '../api/client';
import { streamChat, type ChatEvent } from '../lib/chat';
import { Button, colors, Dot, fonts } from './ui';

type Step = { tool: string; ok?: boolean };
type Turn = { role: 'user' | 'assistant'; text: string; tools: Step[] };
type Pending = { callId: string; tool: string; args: Record<string, unknown> };

const suggestionsFor = (scoped: boolean) =>
  scoped ? ['chat.suggest.deadline', 'chat.suggest.missing', 'chat.suggest.penalty'] : ['chat.suggest.week', 'chat.suggest.open', 'chat.suggest.won'];

function toTurns(d: Schemas['ChatThreadDetail']): Turn[] {
  return d.messages.map((m) => ({ role: m.role, text: m.text, tools: (m.tools ?? []).map((s) => ({ tool: s.tool, ok: s.ok })) }));
}

export function ChatPanel({ tenderId, onClose, narrow }: { tenderId?: string; onClose: () => void; narrow: boolean }) {
  const { t } = useTranslation();
  const [thread, setThread] = useState<Schemas['ChatThread'] | null>(null);
  const [turns, setTurns] = useState<Turn[]>([]);
  const [pending, setPending] = useState<Pending | null>(null);
  const [threads, setThreads] = useState<Schemas['ChatThread'][] | null>(null);
  const [input, setInput] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const scroll = useRef<ScrollViewInstance>(null);
  const abort = useRef<AbortController | null>(null);

  const startNew = useCallback(() => {
    abort.current?.abort();
    setThread(null);
    setTurns([]);
    setPending(null);
    setError(null);
    setThreads(null);
  }, []);

  useEffect(() => startNew(), [tenderId, startNew]);
  useEffect(() => () => abort.current?.abort(), []);

  async function open(id: string) {
    setThreads(null);
    setError(null);
    try {
      const d = unwrap(await api.GET('/chat/threads/{threadId}', { params: { path: { threadId: id } } }));
      setThread(d.thread);
      setTurns(toTurns(d));
      setPending(d.pending ?? null);
    } catch (e) {
      setError(e instanceof ApiError ? e.code : 'error.generic');
    }
  }

  async function showHistory() {
    try {
      setThreads(unwrap(await api.GET('/chat/threads')));
    } catch (e) {
      setError(e instanceof ApiError ? e.code : 'error.generic');
    }
  }

  function apply(e: ChatEvent) {
    setTurns((prev) => {
      const next = [...prev];
      let last = next[next.length - 1];
      if (!last || last.role !== 'assistant') {
        last = { role: 'assistant', text: '', tools: [] };
        next.push(last);
      } else {
        last = { ...last, tools: [...last.tools] };
        next[next.length - 1] = last;
      }
      if (e.type === 'text') last.text += e.text;
      if (e.type === 'tool_start') last.tools.push({ tool: e.tool });
      if (e.type === 'tool_end') {
        const i = last.tools.findIndex((s) => s.tool === e.tool && s.ok === undefined);
        if (i >= 0) last.tools[i] = { tool: e.tool, ok: e.ok };
      }
      return next;
    });
    if (e.type === 'approval') setPending({ callId: e.callId, tool: e.tool, args: e.args });
    if (e.type === 'error') setError(e.code);
    if (e.type === 'done' && e.outcome !== 'done' && e.outcome !== 'needs_approval') setError(`chat.outcome.${e.outcome}`);
    setTimeout(() => scroll.current?.scrollToEnd({ animated: true }), 0);
  }

  async function run(path: (id: string) => string, body: unknown) {
    setBusy(true);
    setError(null);
    abort.current = new AbortController();
    try {
      let th = thread;
      if (!th) {
        th = unwrap(await api.POST('/chat/threads', { body: tenderId ? { tenderId } : {} }));
        setThread(th);
      }
      await streamChat(path(th.id), body, apply, abort.current.signal);
    } catch (e) {
      if ((e as Error).name !== 'AbortError') setError(e instanceof ApiError ? e.code : 'error.generic');
    } finally {
      setBusy(false);
    }
  }

  function send(text: string) {
    const q = text.trim();
    if (!q || busy) return;
    setInput('');
    setPending(null);
    setTurns((prev) => [...prev, { role: 'user', text: q, tools: [] }]);
    void run((id) => `/chat/threads/${id}/messages`, { text: q });
  }

  function decide(approve: boolean) {
    if (!pending) return;
    const callId = pending.callId;
    setPending(null);
    void run((id) => `/chat/threads/${id}/approvals/${encodeURIComponent(callId)}`, { approve });
  }

  return (
    <View style={[s.panel, narrow && s.panelNarrow]} accessibilityRole={'complementary' as never} accessibilityLabel={t('chat.title')}>
      <View style={s.head}>
        <View style={{ flex: 1 }}>
          <Text style={s.title}>{t('chat.title')}</Text>
          <Text style={s.scope} numberOfLines={1}>{thread?.title || t(tenderId ? 'chat.scopeTender' : 'chat.scopeAll')}</Text>
        </View>
        <Pressable onPress={() => void showHistory()} accessibilityRole="button"><Text style={s.headBtn}>{t('chat.history')}</Text></Pressable>
        <Pressable onPress={startNew} accessibilityRole="button"><Text style={s.headBtn}>{t('chat.new')}</Text></Pressable>
        <Pressable onPress={onClose} accessibilityRole="button" accessibilityLabel={t('chat.close')}><Text style={s.headBtn}>✕</Text></Pressable>
      </View>

      {threads ? (
        <ScrollView style={{ flex: 1 }} contentContainerStyle={s.body}>
          {threads.length === 0 ? <Text style={s.muted}>{t('chat.noHistory')}</Text> : null}
          {threads.map((th) => (
            <Pressable key={th.id} onPress={() => void open(th.id)} style={s.threadRow} accessibilityRole="button">
              <Text style={s.threadTitle} numberOfLines={1}>{th.title || t('chat.untitled')}</Text>
              <Text style={s.muted}>{new Date(th.updatedAt).toLocaleString('de-DE', { dateStyle: 'short', timeStyle: 'short' })}</Text>
            </Pressable>
          ))}
        </ScrollView>
      ) : (
        <ScrollView ref={scroll} style={{ flex: 1 }} contentContainerStyle={s.body}>
          {turns.length === 0 ? (
            <View style={{ gap: 8 }}>
              <Text style={s.muted}>{t('chat.intro')}</Text>
              {suggestionsFor(!!tenderId).map((k) => (
                <Pressable key={k} onPress={() => send(t(k))} style={s.suggestion} accessibilityRole="button">
                  <Text style={s.suggestionText}>{t(k)}</Text>
                </Pressable>
              ))}
            </View>
          ) : null}
          {turns.map((turn, i) => (
            <View key={i} style={turn.role === 'user' ? s.user : s.assistant}>
              {turn.tools.map((st, j) => (
                <View key={j} style={s.step}>
                  <Dot tone={st.ok === undefined ? 'info' : st.ok ? 'ok' : 'bad'} pulse={st.ok === undefined} />
                  <Text style={s.stepText}>{t(`chat.tool.${st.tool}`, { defaultValue: st.tool })}</Text>
                </View>
              ))}
              {turn.text ? <Text style={turn.role === 'user' ? s.userText : s.text}>{turn.text}</Text> : null}
            </View>
          ))}
          {busy && turns[turns.length - 1]?.role === 'user' ? (
            <View style={s.step}><Dot tone="info" pulse /><Text style={s.stepText}>{t('chat.thinking')}</Text></View>
          ) : null}
          {pending ? (
            <View style={s.approval}>
              <Text style={s.text}>
                {t(`chat.approve.${pending.tool}`, { defaultValue: t('chat.approve.generic'), status: t(`tenderStatus.${String(pending.args.status ?? '')}`, { defaultValue: String(pending.args.status ?? '') }) })}
              </Text>
              <View style={{ flexDirection: 'row', gap: 8 }}>
                <Button small kind="ok" label={t('chat.confirm')} onPress={() => decide(true)} disabled={busy} />
                <Button small kind="secondary" label={t('chat.decline')} onPress={() => decide(false)} disabled={busy} />
              </View>
            </View>
          ) : null}
          {error ? <Text style={s.error}>{t(error, { defaultValue: t('error.generic') })}</Text> : null}
        </ScrollView>
      )}

      <View style={s.composer}>
        <TextInput
          value={input}
          onChangeText={setInput}
          placeholder={t('chat.placeholder')}
          placeholderTextColor={colors.muted}
          multiline
          style={s.input}
          editable={!busy}
          onKeyPress={(e) => {
            const ne = e.nativeEvent as unknown as { key: string; shiftKey?: boolean; preventDefault?: () => void };
            if (ne.key === 'Enter' && !ne.shiftKey) {
              (e as unknown as { preventDefault?: () => void }).preventDefault?.();
              send(input);
            }
          }}
          accessibilityLabel={t('chat.placeholder')}
        />
        <Button small label={t('chat.send')} onPress={() => send(input)} disabled={busy || !input.trim()} />
      </View>
      <Text style={s.disclaimer}>{t('chat.disclaimer')}</Text>
    </View>
  );
}

const s = StyleSheet.create({
  panel: { width: 380, backgroundColor: colors.sheet, borderLeftWidth: 1, borderColor: colors.rule },
  panelNarrow: { position: 'absolute', top: 0, right: 0, bottom: 0, left: 0, width: 'auto' as never, zIndex: 10, borderLeftWidth: 0 },
  head: { flexDirection: 'row', alignItems: 'center', gap: 10, paddingHorizontal: 14, paddingVertical: 10, borderBottomWidth: 1, borderColor: colors.rule },
  title: { fontFamily: fonts.display, fontSize: 18, fontWeight: '600', color: colors.ink },
  scope: { fontFamily: fonts.text, fontSize: 13, color: colors.muted },
  headBtn: { fontFamily: fonts.text, fontSize: 14, fontWeight: '600', color: colors.agent },
  body: { padding: 14, gap: 12 },
  muted: { fontFamily: fonts.text, fontSize: 14, color: colors.muted },
  suggestion: { borderWidth: 1, borderColor: colors.rule, borderRadius: 3, paddingHorizontal: 10, paddingVertical: 8 },
  suggestionText: { fontFamily: fonts.text, fontSize: 15, color: colors.ink },
  user: { alignSelf: 'flex-end', maxWidth: '85%', backgroundColor: colors.paper, borderRadius: 3, paddingHorizontal: 10, paddingVertical: 8 },
  userText: { fontFamily: fonts.text, fontSize: 15, color: colors.ink },
  assistant: { gap: 6 },
  text: { fontFamily: fonts.text, fontSize: 15, lineHeight: 22, color: colors.ink },
  step: { flexDirection: 'row', alignItems: 'center', gap: 8 },
  stepText: { fontFamily: fonts.text, fontSize: 13, color: colors.agent },
  approval: { backgroundColor: colors.attentionBg, borderLeftWidth: 3, borderColor: colors.attention, padding: 10, gap: 8 },
  error: { fontFamily: fonts.text, fontSize: 14, color: colors.stop },
  threadRow: { paddingVertical: 8, borderBottomWidth: 1, borderColor: colors.rule, gap: 2 },
  threadTitle: { fontFamily: fonts.text, fontSize: 15, fontWeight: '600', color: colors.ink },
  composer: { flexDirection: 'row', alignItems: 'flex-end', gap: 8, padding: 10, borderTopWidth: 1, borderColor: colors.rule },
  input: { flex: 1, minHeight: 40, maxHeight: 140, borderWidth: 1, borderColor: colors.rule, borderRadius: 3, paddingHorizontal: 10, paddingVertical: 8, fontFamily: fonts.text, fontSize: 15, color: colors.ink },
  disclaimer: { fontFamily: fonts.text, fontSize: 12, color: colors.muted, paddingHorizontal: 10, paddingBottom: 8 },
});
