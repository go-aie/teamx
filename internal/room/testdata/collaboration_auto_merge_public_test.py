"""Regression checks for the public observer's acceptance evidence gates."""
import copy
import unittest

from collaboration_auto_merge_public import check_edges, check_final_receipts
from collaboration_codex_evidence import archived, check_receipts


def diamond():
    results = []
    for i, parents in enumerate(((), (0,), (0,), (1, 2))):
        results.append({
            'assignment': {'task': {'native_id': str(i+1)}},
            'delivery': {'commit': 'author-'+str(i)},
            'dependencies': [{'task': {'native_id': str(p+1)}, 'commit': 'author-'+str(p)} for p in parents],
            'code_preparation': {'required': [{'id': 'merged-'+str(p)} for p in parents]},
            'code_merges': [{'receipt': {'result': {'id': 'merged-'+str(i)}}}],
        })
    return results


class PublicDiamondEvidenceTest(unittest.TestCase):
    def test_single_worker_needs_distinct_threads_and_pages_even_without_overlap(self):
        assignments = [dict(id=n, phase='archived') for n in ('left', 'right')]
        receipts = {a['id']: dict(assignment=a['id'], thread='thread-'+a['id'],
                                  native_turn='turn', page='page-'+a['id']) for a in assignments}
        self.assertFalse(archived([assignments[0], dict(id='right', phase='prepared')], 2))
        self.assertTrue(archived(assignments, 2))
        check_receipts(assignments, receipts, 2)
        for field in ('thread', 'page'):
            with self.subTest(field=field), self.assertRaises(AssertionError):
                reused = copy.deepcopy(receipts)
                reused['right'][field] = reused['left'][field]
                check_receipts(assignments, reused, 2)

    def test_transitive_ancestor_keeps_original_direct_edges(self):
        results = diamond()
        before = copy.deepcopy(results)
        check_edges(results)
        self.assertEqual(results, before)

    def test_redundant_final_edge_is_rejected(self):
        results = diamond()
        results[3]['dependencies'].append({'task': {'native_id': '1'}, 'commit': 'author-0'})
        with self.assertRaises(AssertionError):
            check_edges(results)

    def test_same_number_in_another_repository_is_rejected(self):
        results = diamond()
        results[3]['dependencies'][0]['task']['repository'] = 'another-repo'
        with self.assertRaises(AssertionError):
            check_edges(results)

    def test_missing_dependency_result_is_rejected(self):
        results = diamond()
        results[3]['code_preparation']['required'].pop()
        with self.assertRaises(AssertionError):
            check_edges(results)

    def test_wrong_ancestor_author_or_result_is_rejected(self):
        for field in ('author', 'result'):
            with self.subTest(field=field):
                results = diamond()
                if field == 'author':
                    results[1]['dependencies'][0]['commit'] = 'stale-author'
                else:
                    results[1]['code_preparation']['required'][0]['id'] = 'stale-result'
                with self.assertRaises(AssertionError):
                    check_edges(results)

    def test_duplicate_preparation_cannot_hide_missing_peer(self):
        results = diamond()
        results[3]['code_preparation']['required'][1] = results[3]['code_preparation']['required'][0]
        with self.assertRaises(AssertionError):
            check_edges(results)

    def test_author_checks_cannot_substitute_for_merge_result_checks(self):
        version = {'id': 'author'}
        author = {'id': 'a', 'decision': 'accepted', 'delivery_id': 'delivery',
                  'subject': {'stage': 'author', 'version': version},
                  'checks': [{'source': 'independent_execution', 'required': True, 'result': 'passed', 'commit': 'author'}]}
        result = copy.deepcopy(author)
        result.update(id='r', subject={'stage': 'merge_result', 'merge_request_id': 'merge', 'version': {'id': 'merged'}})
        e = {'delivery_id': 'delivery', 'delivery': {'commit': 'author'},
             'acceptances': [author, result],
             'code_merges': [{'request_id': 'merge', 'acceptance_id': 'a', 'receipt': {'result': {'id': 'merged'}}}],
             'finish_receipts': {'s': {'action': 'submit', 'done': True, 'native_started': True},
                                 'c': {'action': 'close_completed', 'acceptance_id': 'r', 'done': True, 'native_started': True, 'result_verified': True}}}
        with self.assertRaises(AssertionError):
            check_final_receipts(e)
        result['checks'][0]['commit'] = 'merged'
        check_final_receipts(e)


if __name__ == '__main__':
    unittest.main()
