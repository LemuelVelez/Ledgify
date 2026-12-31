import { useCallback, useState } from "react";
import type { ApiClient } from "./client";
import type { Channel, DeliveryChannel } from "./payout";

export function useOtpChannels(api: ApiClient) {
  const [channels, setChannels] = useState<DeliveryChannel[]>([]);
  const [channel, setChannel] = useState<Channel | "">("");
  const refreshChannels = useCallback(async () => {
    setChannels([]);
    try {
      const available = await api.call<DeliveryChannel[]>("/otp/channels");
      setChannels(available);
      setChannel(previous => available.some(item => item.channel === previous) ? previous : available[0]?.channel ?? "");
    } catch (error) {
      setChannel("");
      throw error;
    }
  }, [api]);
  const channelOptions = channels.map(item => ({ value: item.channel, label: `${item.channel === "sms" ? "SMS" : "Email"} · ${item.maskedDestination}` }));
  const channelAvailable = channels.some(item => item.channel === channel);
  return { channel, setChannel, channelOptions, channelAvailable, refreshChannels };
}
