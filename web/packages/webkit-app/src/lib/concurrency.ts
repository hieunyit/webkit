import type { WebkitApiClient } from '@hieunyit/webkit-core';

/** GET lại đối tượng cha để nạp ETag mới nhất, rồi trả về giá trị If-Match (thành viên nhóm so với version của nhóm). */
export async function freshGroupIfMatch(api: WebkitApiClient, groupId: string): Promise<string | undefined> {
  await api.GET('/groups/{group_id}', { path: { group_id: groupId } });
  return api.getCachedEtag(`/groups/${encodeURIComponent(groupId)}`);
}
