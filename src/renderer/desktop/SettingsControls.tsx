import { createContext, useContext, useId } from 'react';
import type { Preferences } from '../hooks/usePreferenceChanges';

export const SettingsControlState = createContext<{ pending?: Preferences; locked: boolean }>({ locked: false });

function navigateOptions(event: React.KeyboardEvent<HTMLDivElement>, index: number, choose: (next: number) => void) {
  const group = event.currentTarget;
  if (group.getAttribute('aria-disabled') === 'true') return;
  const items = group.querySelectorAll<HTMLButtonElement>('button[role="radio"]');
  if (!items.length) return;
  const last = items.length - 1;
  const keys: Record<string, number> = {
    ArrowLeft: index ? index - 1 : last,
    ArrowUp: index ? index - 1 : last,
    ArrowRight: index === last ? 0 : index + 1,
    ArrowDown: index === last ? 0 : index + 1,
    Home: 0,
    End: last
  };
  const next = keys[event.key];
  if (typeof next !== 'number') return;
  event.preventDefault();
  items[next].focus();
  if (next !== index) choose(next);
}

export type SegmentedOption<T extends string | number> = {
  readonly value: T;
  readonly label: string;
  readonly icon?: React.ReactNode;
  readonly title?: string;
};

type SegmentedProps<T extends string | number> = {
  label: string;
  value: T;
  options: readonly SegmentedOption<T>[];
  disabled?: boolean;
  onChange: (value: T) => void;
};

type SettingsSegmentedProps<T extends string | number> = SegmentedProps<T> & {
  field?: keyof Preferences;
  inline?: boolean;
  toneOverride?: 'purple' | 'indigo' | 'emerald' | 'neutral';
};

export function SettingsSegmented<T extends string | number>({
  label,
  value,
  options,
  field,
  disabled: unavailable,
  onChange,
  inline = false,
  toneOverride
}: SettingsSegmentedProps<T>) {
  const labelId = useId();
  const { pending, locked } = useContext(SettingsControlState);
  const disabled = locked || unavailable;
  const applying = field && pending?.[field] !== undefined;
  const isRefresh = options.length > 2;
  const tone =
    disabled && !pending ? 'locked' : (toneOverride ?? (isRefresh ? (value === 0 ? 'neutral' : 'indigo') : 'purple'));

  const control = (
    <SegmentedControl
      className={`is-tone-${tone}${inline ? ' is-inline' : ''}`}
      label={label}
      labelId={inline ? undefined : labelId}
      options={options}
      value={value}
      onChange={onChange}
      disabled={disabled}
      applying={applying}
    />
  );

  if (inline) return control;

  return (
    <div className="field settings-control-field mac-seg-field">
      <span id={labelId}>{label}</span>
      {control}
    </div>
  );
}

export function SegmentedControl<T extends string | number>({
  label,
  labelId,
  value,
  options,
  onChange,
  disabled,
  applying,
  className
}: SegmentedProps<T> & { className: string; labelId?: string; applying?: boolean }) {
  const activeIndex = Math.max(
    0,
    options.findIndex((option) => option.value === value)
  );
  return (
    <div
      className={`mac-seg-control ${className}${disabled ? ' is-disabled' : ''}`}
      role="radiogroup"
      aria-busy={applying || undefined}
      aria-labelledby={labelId}
      aria-label={labelId ? undefined : label}
      aria-disabled={disabled || undefined}
      style={
        {
          '--seg-count': options.length,
          '--seg-index': activeIndex
        } as React.CSSProperties
      }
      onKeyDown={(event) => navigateOptions(event, activeIndex, (index) => onChange(options[index].value))}
    >
      <span className="mac-seg-thumb" aria-hidden="true" />
      {options.map((option) => {
        const active = option.value === value;
        return (
          <button
            key={String(option.value)}
            type="button"
            role="radio"
            aria-checked={active}
            aria-label={option.icon ? option.label : undefined}
            title={option.title ?? (option.icon ? option.label : undefined)}
            className={`mac-seg-option${active ? ' is-active' : ''}`}
            disabled={disabled && !applying}
            tabIndex={active ? 0 : -1}
            onClick={() => {
              if (!disabled && !active) onChange(option.value);
            }}
          >
            {option.icon ?? option.label}
          </button>
        );
      })}
    </div>
  );
}

type SettingsSwitchProps = {
  label: string;
  checked: boolean;
  field?: keyof Preferences;
  disabled?: boolean;
  onChange: (checked: boolean) => void;
};

export function SettingsSwitch({ label, field, checked, disabled: unavailable, onChange }: SettingsSwitchProps) {
  const { pending, locked } = useContext(SettingsControlState);
  const disabled = locked || unavailable;
  return (
    <button
      type="button"
      role="switch"
      aria-busy={(field && pending?.[field] !== undefined) || undefined}
      aria-checked={checked}
      aria-label={label}
      className={`settings-switch${checked ? ' is-on' : ''}`}
      disabled={disabled}
      onClick={() => {
        if (!disabled) onChange(!checked);
      }}
    >
      <span className="settings-switch-thumb" aria-hidden="true" />
    </button>
  );
}
