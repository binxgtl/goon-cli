//! Offline release-mode microbenchmark of the local lexical index (no provider or filesystem I/O).
//! Run `cargo run --locked --release --example bench_local_index` on each revision on the same machine.
use goon::rag::{AddDocument, Chunk, LexicalIndex};
use std::hint::black_box;
use std::time::Instant;

#[tokio::main(flavor = "current_thread")]
async fn main() -> anyhow::Result<()> {
    let mut index = LexicalIndex::new(None, Some(5_000), None);
    let docs = (0..10_000)
        .map(|i| AddDocument {
            id: None,
            chunk: Chunk {
                path: format!("src/module_{:04}/part_{i:05}.rs", (i * 37) % 131),
                start_line: 1,
                end_line: 4,
                content: format!("{}\ncategory_{:02} task_{i:05}", "fn load_local_state() { read_config(settings); }\n".repeat(14), i % 32),
            },
        })
        .collect();
    let start = Instant::now();
    index.add(docs).await?;
    let add_ms = start.elapsed().as_secs_f64() * 1_000.;
    assert_eq!(index.len(), 5_000);
    let mut times = Vec::new();
    let mut fingerprint = 0u64;
    for n in 0..51 {
        let query = format!("category_{:02} settings", n % 32);
        let start = Instant::now();
        let hits = black_box(index.retrieve(black_box(&query), 10).await?);
        let us = start.elapsed().as_secs_f64() * 1e6;
        if n > 0 {
            times.push(us);
        } // Exclude first query from latency distribution.
        assert_eq!(hits.len(), 10);
        for hit in hits {
            for &b in hit.chunk.path.as_bytes() {
                fingerprint = fingerprint.wrapping_mul(31).wrapping_add(b as u64);
            }
        }
    }
    times.sort_by(f64::total_cmp);
    println!("add_10000_clip_5000_ms={add_ms:.2} retrieve_top10_median_us={:.2} fingerprint={fingerprint:016x}", times[times.len() / 2]);
    Ok(())
}
