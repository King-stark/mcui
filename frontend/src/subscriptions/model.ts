import { useMutation, useQueryClient } from '@tanstack/react-query';
import { apiRequest, type ClientItem, type InboundItem } from '../api';

export interface Group {
  id: number;
  name: string;
  inboundIds: number[];
  region: string;
}

export interface ProfileOptions {
  include: string;
  exclude: string;
  protocols: string[];
  regions: string[];
  renamePattern: string;
  renameReplacement: string;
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
    groupIds: [...new Set(profile?.groupIds)], templateId: profile?.templateId ?? 0,
    options: {
      include: options?.include ?? '', exclude: options?.exclude ?? '',
      protocols: options?.protocols ?? [], regions: options?.regions ?? [],
      renamePattern: options?.renamePattern ?? '', renameReplacement: options?.renameReplacement ?? '',
      prefix: options?.prefix ?? '', suffix: options?.suffix ?? '', addFlag: options?.addFlag ?? false,
      sort: options?.sort || 'group',
    },
  };
}

export function useSubscriptionMutation(resource: Resource, onSuccess: () => void) {
  const cache = useQueryClient();
  return useMutation({
    mutationFn: ({ id, draft }: { id?: number; draft: GroupDraft | ProfileDraft } | { id: number; draft?: never }) =>
      apiRequest(`/api/subscriptions/${resource}${id ? `/${id}` : ''}`, {
        method: !draft ? 'DELETE' : id ? 'PUT' : 'POST', body: draft && JSON.stringify(draft),
      }),
    onSuccess: async () => {
      await cache.invalidateQueries({ queryKey: [`subscription-${resource}`] });
      onSuccess();
    },
  });
}
