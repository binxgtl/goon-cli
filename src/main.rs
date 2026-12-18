fn main() {
    goon::tui::install_panic_hook();
    let argv: Vec<String> = std::env::args().skip(1).collect();
    // Metadata-only invocations use the same parser and output path but need no worker pool.
    let mut builder = match argv.as_slice() {
        [flag] if matches!(flag.as_str(), "-h" | "--help" | "-v" | "--version") => tokio::runtime::Builder::new_current_thread(),
        _ => tokio::runtime::Builder::new_multi_thread(),
    };
    let runtime = builder.enable_all().build().expect("tokio runtime");
    let code = runtime.block_on(goon::cli::main(argv));
    runtime.shutdown_timeout(std::time::Duration::from_millis(500));
    std::process::exit(code);
}
