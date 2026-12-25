import type { AiConfig } from "@postern/protocol";

/** The provider choice: "openai" is the OpenAI-compatible provider at OpenAI's own address. */
export type AiProviderChoice = "anthropic" | "openai" | "openai-compatible";
export const OPENAI_URL = "https://api.openai.com";

export function providerChoice(c: Pick<AiConfig, "provider" | "baseUrl">): AiProviderChoice {
  if (c.provider !== "openai-compatible") return "anthropic";
  return /^https:\/\/api\.openai\.com(\/v1)?\/?$/i.test(c.baseUrl ?? "") ? "openai" : "openai-compatible";
}

export function providerRequest(choice: AiProviderChoice, baseUrl: string): { provider: AiConfig["provider"]; baseUrl?: string } {
  if (choice === "anthropic") return { provider: "anthropic" };
  return { provider: "openai-compatible", baseUrl: choice === "openai" ? OPENAI_URL : baseUrl.trim() || undefined };
}
