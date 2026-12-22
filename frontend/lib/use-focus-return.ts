import { useRef } from "react";

// Buttons register under a key so focus can return to the one that opened a
// detail panel, after the panel closes or Escape is pressed.
export function useFocusReturn() {
  const buttonRefs = useRef(new Map<string, HTMLButtonElement>());

  const registerButton = (key: string, element: HTMLButtonElement | null) => {
    if (element === null) {
      buttonRefs.current.delete(key);
    } else {
      buttonRefs.current.set(key, element);
    }
  };

  const restoreFocus = (key: string | null) => {
    if (key === null) return;
    buttonRefs.current.get(key)?.focus({ preventScroll: true });
  };

  const buttonFor = (key: string): HTMLButtonElement | null => buttonRefs.current.get(key) ?? null;

  return { registerButton, restoreFocus, buttonFor };
}
