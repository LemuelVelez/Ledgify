import type { Period } from "@/types/ledger";
export type CheckoutInput=Period&{feeId:string;amountCentavos:number;clientOpId:string;returnMode?:"browser"};
export type Checkout=Period&{id:string;paymentId:string;feeId:string;amountCentavos:number;referenceNumber:string;status:string;checkoutUrl?:string};

export function safeCheckoutUrl(value: string): string {
  const url = new URL(value);
  if (url.protocol !== "https:" || !["checkout.xendit.co", "xen.to", "checkout-staging.xendit.co", "dev.xen.to"].includes(url.hostname) || url.port || url.username || url.password) throw new Error("Unexpected checkout destination.");
  return url.href;
}
