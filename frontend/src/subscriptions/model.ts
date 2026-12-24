import { useMutation, useQueryClient } from '@tanstack/react-query';
import { apiRequest, type ClientItem, type InboundItem } from '../api';

export interface Group {
  id: number;
  name: string;
  inboundIds: number[];
  region: string;
}

export interface Remote {
  id: number;
  name: string;
  count: number;
  updatedAt: number;
}

export interface ClashRouting {
  preset: '' | 'bypass' | 'acl-lite' | 'acl-standard';
  interval: number;
  regionGroups: boolean;
  disabled: string[];
  groups: { name: string; type: 'select' | 'url-test'; region: string; filter: string }[];
  providers: { name: string; url: string; behavior: string; format: string; target: string; interval: number }[];
}

export function routingDraft(r?: ClashRouting): ClashRouting {
  return {
    preset: r?.preset ?? '', interval: r?.interval || 86400, regionGroups: !!r?.regionGroups,
    disabled: r?.disabled ?? [], groups: r?.groups ?? [], providers: r?.providers ?? [],
  };
}

export function hasClashOptions(options: ProfileOptions) {
  const r = options.clashRouting;
  return !!(options.clashOverride?.trim() || r?.preset || r?.regionGroups || r?.providers?.length || r?.groups?.length);
}

export interface ProfileOptions {
  clashRouting?: ClashRouting;
  include: string;
  exclude: string;
  protocols: string[];
  regions: string[];
  renamePattern?: string;
  renameReplacement?: string;
  renameRules: { pattern: string; replacement: string }[];
  clashOverride: string;
  prefix: string;
  suffix: string;
  addFlag: boolean;
  sort: 'group' | 'name' | 'region' | 'protocol';
}

export interface Profile {
  id: number;
  name: string;
  enabled: boolean;
  clientId: number;
  groupIds: number[];
  inboundIds: number[];
  remoteIds: number[];
  followClient: boolean;
  isDefault: boolean;
  templateId: number;
  shareId: string;
  options: ProfileOptions;
}

export interface Template {
  id: number;
  name: string;
  format: 'clash' | 'singbox';
}

export interface Catalog {
  clients: ClientItem[];
  groups: Group[];
  profiles: Profile[];
  remotes: Remote[];
  inbounds: InboundItem[];
  templates: Template[];
}

export type ProfileDraft = Omit<Profile, 'id' | 'shareId'>;
export type GroupDraft = Omit<Group, 'id'>;
export type Resource = 'groups' | 'profiles';

// Only send editable fields, including when previewing older profiles with partial options.
export function profileDraft(profile?: Profile): ProfileDraft {
  const options = profile?.options;
  return {
    name: profile?.name ?? '', enabled: profile?.enabled ?? true, clientId: profile?.clientId ?? 0,
    inboundIds: [...new Set(profile?.inboundIds)], remoteIds: [...new Set(profile?.remoteIds)],
    followClient: profile?.followClient ?? false, isDefault: profile?.isDefault ?? false,
    groupIds: [...new Set(profile?.groupIds)], templateId: profile?.templateId ?? 0,
    options: {
      include: options?.include ?? '', exclude: options?.exclude ?? '',
      protocols: options?.protocols ?? [], regions: options?.regions ?? [],
      renameRules: [
        ...(options?.renamePattern ? [{ pattern: options.renamePattern, replacement: options.renameReplacement ?? '' }] : []),
        ...(options?.renameRules ?? []),
      ],
      clashRouting: options?.clashRouting && routingDraft(options.clashRouting),
      clashOverride: options?.clashOverride ?? '',
      prefix: options?.prefix ?? '', suffix: options?.suffix ?? '', addFlag: options?.addFlag ?? false,
      sort: options?.sort || 'group',
    },
  };
}

type CatalogResult<R extends Resource> = { groups: Group; profiles: Profile }[R] | undefined;

export function useSubscriptionMutation<R extends Resource>(resource: R, onSuccess: (saved: CatalogResult<R>) => void) {
  const cache = useQueryClient();
  return useMutation({
    mutationFn: ({ id, draft }: { id?: number; draft: GroupDraft | ProfileDraft } | { id: number; draft?: never }) =>
      apiRequest<CatalogResult<R>>(`/api/subscriptions/${resource}${id ? `/${id}` : ''}`, {
        method: !draft ? 'DELETE' : id ? 'PUT' : 'POST', body: draft && JSON.stringify(draft),
      }),
    onSuccess: async saved => {
      await cache.invalidateQueries({ queryKey: [`subscription-${resource}`] });
      onSuccess(saved);
    },
  });
}
