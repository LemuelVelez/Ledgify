import { safeCheckoutUrl } from "./checkout";

// Call from a user press handler; opening a tab after an asynchronous API
// request is commonly blocked by browsers. Never navigate away from the
// authenticated tab because the web session is deliberately memory-only.
export async function openHostedCheckout(value: string): Promise<void> {
  window.open(safeCheckoutUrl(value), "_blank", "noopener,noreferrer");
}
