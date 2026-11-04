import type { Service } from "../contract";

export const services: Service[] = [
  { id: "checkout-api", repo: "acme/checkout-api" },
  { id: "web-frontend", repo: "acme/web-frontend" },
  { id: "search-api", repo: "acme/search-api" },
  { id: "payments", repo: "acme/payments" },
  { id: "edge-router", repo: "acme/edge-router" },
];
