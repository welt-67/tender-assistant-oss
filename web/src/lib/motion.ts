import { useEffect, useState } from 'react';
import { AccessibilityInfo } from 'react-native';

export function useReducedMotion(): boolean {
  const [reduced, setReduced] = useState(false);
  useEffect(() => {
    let alive = true;
    AccessibilityInfo.isReduceMotionEnabled().then((v) => alive && setReduced(v)).catch(() => undefined);
    const sub = AccessibilityInfo.addEventListener('reduceMotionChanged', setReduced);
    return () => {
      alive = false;
      sub?.remove();
    };
  }, []);
  return reduced;
}

export function loadWebFonts() {
  if (typeof document === 'undefined' || document.getElementById('ta-fonts')) return;
  const link = document.createElement('link');
  link.id = 'ta-fonts';
  link.rel = 'stylesheet';
  link.href = 'https://fonts.googleapis.com/css2?family=Barlow:wght@400;500;600;700&family=Barlow+Semi+Condensed:wght@500;600&display=swap';
  document.head.appendChild(link);
  const style = document.createElement('style');
  style.textContent = [
    '@keyframes ta-scan { 0% { top: 0 } 100% { top: calc(100% - 2px) } }',
    '@keyframes ta-settle { from { background-color: #FFE58A } to { background-color: transparent } }',
    '@media (prefers-reduced-motion: reduce) { * { animation: none !important; transition: none !important } }',
    ':focus-visible { outline: 2px solid #005387; outline-offset: 2px }',
  ].join('\n');
  document.head.appendChild(style);
}
