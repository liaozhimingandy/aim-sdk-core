export interface AimResult {
  code: number;
  data: string;
  error: string;
}

export class AimSdk {
  constructor(libraryPath?: string);
  version(): string;
  onEvent(handler: ((event: string, data: unknown) => void) | null): void;
  init(config: Record<string, unknown> | string, operationId?: string): number;
  uninit(operationId?: string): void;
  login(userId: string, token: string, operationId?: string): Promise<AimResult>;
  logout(operationId?: string): Promise<AimResult>;
  call(method: string, args?: unknown[], operationId?: string): Promise<AimResult>;
  callSync(method: string, args?: unknown[], operationId?: string): Promise<AimResult>;
  loginStatus(operationId?: string): number;
  loginUserId(): string;
}
