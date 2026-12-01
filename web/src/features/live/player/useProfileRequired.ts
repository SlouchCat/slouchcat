import { useQueryClient } from '@tanstack/react-query';
import { useNavigate } from '@tanstack/react-router';
import { useEffect } from 'react';
import { sessionQuery } from '@/app/session';

/**
 * The players' way back to the profile picker (concept 28 stage 5, E-28-63 (b), AK-L-366): when
 * a request outside the query cache answers 403 `profile_required` (the primary profile replaced
 * the PIN of this profile, which ends the choice of the profile but not the sign-in), the session
 * is read again and the picker opens, as the query cache does it for every other page.
 */
export function useProfileRequired(required: boolean): void {
  const client = useQueryClient();
  const navigate = useNavigate();
  useEffect(() => {
    if (!required) return;
    void client.invalidateQueries({ queryKey: sessionQuery.queryKey });
    void navigate({ to: '/profiles' });
  }, [client, navigate, required]);
}
