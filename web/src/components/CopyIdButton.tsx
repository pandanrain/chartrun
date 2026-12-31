import { useState } from 'react';
import { Check, Copy } from 'lucide-react';
import { useI18n } from '../i18n';

interface CopyIdButtonProps {
  id: string;
  onNotify?: (msg: string) => void;
}

// Subtle icon-only button for developers to copy an internal pipeline ID on demand
// without cluttering the UI with raw identifier strings.
export function CopyIdButton({ id, onNotify }: CopyIdButtonProps) {
  const { locale } = useI18n();
  const isZh = locale === 'zh-CN';
  const [copied, setCopied] = useState(false);

  if (!id) return null;

  const handleCopy = async (e: React.MouseEvent) => {
    e.stopPropagation();
    try {
      if (navigator.clipboard && window.isSecureContext) {
        await navigator.clipboard.writeText(id);
      } else {
        const ta = document.createElement('textarea');
        ta.value = id;
        ta.style.position = 'fixed';
        ta.style.opacity = '0';
        document.body.appendChild(ta);
        ta.select();
        document.execCommand('copy');
        document.body.removeChild(ta);
      }
      setCopied(true);
      onNotify?.(isZh ? `已复制标识：${id}` : `Copied ID: ${id}`);
      window.setTimeout(() => setCopied(false), 1800);
    } catch {
      onNotify?.(isZh ? '复制失败' : 'Copy failed');
    }
  };

  return (
    <button
      type="button"
      onClick={handleCopy}
      title={isZh ? `复制内部标识：${id}` : `Copy ID: ${id}`}
      aria-label={isZh ? `复制内部标识 ${id}` : `Copy ID ${id}`}
      className="inline-flex h-5 w-5 shrink-0 cursor-pointer items-center justify-center rounded text-slate-300 transition-colors hover:bg-slate-100 hover:text-slate-600"
    >
      {copied ? <Check className="h-3 w-3 text-emerald-600" /> : <Copy className="h-3 w-3" />}
    </button>
  );
}
