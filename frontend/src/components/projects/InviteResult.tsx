import { motion } from 'framer-motion'
import { Check, Copy, Link2, MailCheck, X } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { Button } from '@/components/ui/Button'
import { inviteLink } from '@/lib/teams'

/**
 * Shown after inviting someone who has no Nexus account yet: the link and
 * the code to pass on, each with a copy button.
 */
export function InviteResult({
  email,
  token,
  emailSent,
  place,
  onDismiss,
}: {
  email: string
  token: string
  emailSent: boolean
  /** "Checkout service", "Acme": what they're joining. */
  place: string
  onDismiss: () => void
}) {
  const link = token ? inviteLink(token) : ''
  return (
    <motion.div
      initial={{ opacity: 0, y: -4 }}
      animate={{ opacity: 1, y: 0 }}
      transition={{ duration: 0.2 }}
      role="status"
      className="space-y-3 rounded-lg border border-teal/30 bg-teal-soft px-4 py-3"
    >
      <div className="flex items-start gap-2">
        <MailCheck className="mt-0.5 h-4 w-4 shrink-0 text-teal" aria-hidden />
        <div className="min-w-0 flex-1 text-sm">
          <p className="font-medium text-fg">Invite sent — share this code or link</p>
          <p className="mt-0.5 text-xs leading-relaxed text-fg-dim">
            {email} doesn’t have a Nexus account yet.{' '}
            {emailSent ? 'We emailed them a link to join ' : 'Send them this link to join '}
            {place}. They sign up with {email}, then open the link or paste the code under “Join with a code”. It works for 14 days.
          </p>
        </div>
        <button
          type="button"
          aria-label="Dismiss"
          onClick={onDismiss}
          className="inline-flex h-7 w-7 shrink-0 items-center justify-center rounded-md text-fg-dim transition-colors hover:bg-raised hover:text-fg"
        >
          <X className="h-3.5 w-3.5" />
        </button>
      </div>
      {token ? (
        <div className="grid gap-2 sm:grid-cols-2">
          <CopyField label="Link" value={link} icon={<Link2 className="h-3.5 w-3.5" aria-hidden />} />
          <CopyField label="Code" value={token} icon={<Copy className="h-3.5 w-3.5" aria-hidden />} />
        </div>
      ) : null}
    </motion.div>
  )
}

function CopyField({ label, value, icon }: { label: string; value: string; icon: ReactNode }) {
  const [copied, setCopied] = useState<'idle' | 'done' | 'failed'>('idle')
  const copy = () => {
    const done = navigator.clipboard?.writeText(value)
    if (!done) {
      setCopied('failed')
      return
    }
    done.then(
      () => {
        setCopied('done')
        window.setTimeout(() => setCopied('idle'), 1800)
      },
      () => setCopied('failed'),
    )
  }
  return (
    <div className="flex min-w-0 items-center gap-2 rounded-lg border border-border bg-surface px-2.5 py-1.5">
      <span className="shrink-0 text-[11px] text-muted">{label}</span>
      <code className="min-w-0 flex-1 truncate font-mono text-[11px] text-fg-dim" title={value}>
        {value}
      </code>
      <Button
        type="button"
        size="sm"
        variant={copied === 'done' ? 'confirm' : 'outline'}
        onClick={copy}
        aria-label={`Copy invite ${label.toLowerCase()}`}
        className="h-7 shrink-0 px-2"
      >
        {copied === 'done' ? <Check className="h-3.5 w-3.5" aria-hidden /> : icon}
        {copied === 'done' ? 'Copied' : copied === 'failed' ? 'Select & copy' : 'Copy'}
      </Button>
    </div>
  )
}
