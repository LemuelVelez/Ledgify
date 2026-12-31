import * as WebBrowser from "expo-web-browser";
import { safeCheckoutUrl } from "./checkout";

export async function openHostedCheckout(value: string): Promise<void> {
  await WebBrowser.openAuthSessionAsync(safeCheckoutUrl(value), "ledgify://checkout-result");
}
