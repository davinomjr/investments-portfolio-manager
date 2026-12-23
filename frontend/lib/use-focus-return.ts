import { useRef } from "react";

// Depth, not a boolean, so a restore nested inside another restore stays marked.
let restoringDepth = 0;

// Focus handed back after a panel closes is not the reader moving focus, so a
// focus preview must not open for it. Focus events fire synchronously inside .focus().
export function focusRestoring(element: HTMLElement, options?: FocusOptions): void {
  restoringDepth++;
  try {
    element.focus(options);
  } finally {
    restoringDepth--;
  }
}

export function isRestoringFocus(): boolean {
  return restoringDepth > 0;
}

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
    const element = buttonRefs.current.get(key);
    if (element !== undefined) focusRestoring(element, { preventScroll: true });
  };

  const buttonFor = (key: string): HTMLButtonElement | null => buttonRefs.current.get(key) ?? null;

  return { registerButton, restoreFocus, buttonFor };
}
