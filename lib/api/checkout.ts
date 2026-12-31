import type { Period } from "@/types/ledger";
export type CheckoutInput=Period&{feeId:string;amountCentavos:number;clientOpId:string};
export type Checkout=Period&{id:string;paymentId:string;feeId:string;amountCentavos:number;referenceNumber:string;status:string;checkoutUrl?:string};
