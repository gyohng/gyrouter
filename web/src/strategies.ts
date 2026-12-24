// lands is the target, of three, that each of eight requests in a row goes to; sessions, the
// conversation each belongs to; lasts, how long each takes. They are what its picture shows; the weights there are 3, 1 and 1.
export type Strategy = {
  id: string
  name: string
  says: string
  lands: string
  sessions?: string
  lasts?: string
}

// Where a policy starts its walk over a model's targets.
export const strategies: Strategy[] = [
  {
    id: 'failover',
    name: 'Failover',
    says: 'Always starts at the first target. Uses up a subscription before a paid key.',
    lands: '11111111',
  },
  {
    id: 'round-robin',
    name: 'Round robin',
    says: 'Starts at the next target each request. Spreads load over equal accounts.',
    lands: '12312312',
  },
  {
    id: 'weighted',
    name: 'Weighted',
    says: 'Takes turns by weight: a target of weight 3 gets three requests for every one that weight 1 gets. For accounts of different sizes. Weights are set beside the targets.',
    lands: '12131121',
  },
  {
    id: 'random',
    name: 'Random',
    says: 'Starts at a target picked by chance. For clients whose requests come in a regular pattern, which round robin could fall in step with.',
    lands: '31132123',
  },
  {
    id: 'sticky',
    name: 'Sticky',
    says: 'Keeps a conversation on one account, so its prompt cache stays warm.',
    lands: '22123132',
    sessions: 'aabacbca',
  },
  {
    id: 'least-busy',
    name: 'Least busy',
    says: 'Starts at the target whose account has the fewest requests in flight, the first in the list among equals. For accounts with concurrency limits.',
    lands: '12323312',
    lasts: '62131321',
  },
]
