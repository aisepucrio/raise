import { useEffect, useEffectEvent, useRef, useState } from "react";
import { Search } from "lucide-react";

import { FormInput } from "@/components/form";
import { cn } from "@/lib/utils";

export type SearchBarProps = {
  id: string;
  onSearchChange: (searchTerm: string) => void;
  // Fires with true while the user's typed text hasn't yet settled past the
  // debounce window, and false once onSearchChange is emitted.
  onPendingChange?: (isPending: boolean) => void;
  label?: string;
  placeholder?: string;
  title?: string;
  debounceMs?: number;
  disabled?: boolean;
  expandable?: boolean;
};

export function SearchBar({
  id,
  onSearchChange,
  onPendingChange,
  label = "Search",
  placeholder = "Type...",
  title,
  debounceMs = 350,
  disabled = false,
  expandable = false,
}: SearchBarProps) {
  const [inputValue, setInputValue] = useState("");
  const [isFocused, setIsFocused] = useState(false);
  const committedRef = useRef("");
  const pendingRef = useRef(false);
  const onSearchChangeEvent = useEffectEvent(onSearchChange);
  const onPendingChangeEvent = useEffectEvent((isPending: boolean) => {
    pendingRef.current = isPending;
    onPendingChange?.(isPending);
  });

  const isExpanded = expandable && (isFocused || Boolean(inputValue.trim()));

  // Debounce to avoid firing a query on every keystroke.
  useEffect(() => {
    const trimmed = inputValue.trim();
    if (trimmed === committedRef.current) {
      if (pendingRef.current) onPendingChangeEvent(false);
      return;
    }

    onPendingChangeEvent(true);
    const timeoutId = window.setTimeout(() => {
      committedRef.current = trimmed;
      onSearchChangeEvent(trimmed);
      onPendingChangeEvent(false);
    }, debounceMs);

    return () => window.clearTimeout(timeoutId);
  }, [inputValue, debounceMs]);

  // Clear pending state if unmounted mid-debounce.
  useEffect(() => {
    return () => {
      if (pendingRef.current) onPendingChangeEvent(false);
    };
  }, []);

  return (
    <div
      title={title}
      className={cn(
        "min-w-0",
        !expandable && "w-full",
        expandable &&
          "w-full xl:w-[15rem] xl:transition-[width] xl:duration-300 xl:ease-out motion-reduce:transition-none",
        expandable && isExpanded && "xl:w-[28rem]",
      )}
    >
      <FormInput
        id={id}
        label={label}
        placeholder={placeholder}
        icon={<Search className="size-4" />}
        value={inputValue}
        onChange={(event) => setInputValue(event.target.value)}
        onFocus={() => setIsFocused(true)}
        onBlur={() => setIsFocused(false)}
        wrapperClassName="min-w-0"
        disabled={disabled}
      />
    </div>
  );
}
